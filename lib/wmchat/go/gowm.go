// gowm.go
//
// Copyright (c) 2021-2026 Kristofer Berggren
// All rights reserved.
//
// nchat is distributed under the MIT license, see LICENSE for details.

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"math/rand"
	"mime"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/store"

	"github.com/mdp/qrterminal"

	_ "github.com/mattn/go-sqlite3"
	"github.com/skip2/go-qrcode"
	"go.mau.fi/libsignal/logger"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

var whatsmeowDate int = 20261202

type JSONMessage []json.RawMessage
type JSONMessageType string

type intString struct {
	i int
	s string
}

type State int64

const (
	None State = iota
	Connecting
	Connected
	Disconnected
	Outdated
)

var (
	mx          sync.Mutex
	nextConnId  int                          = 0
	clients     map[int]*whatsmeow.Client    = make(map[int]*whatsmeow.Client)
	paths       map[int]string               = make(map[int]string)
	contacts    map[int]map[string]string    = make(map[int]map[string]string)
	senders     map[int]map[string]string    = make(map[int]map[string]string)
	states      map[int]State                = make(map[int]State)
	timeReads   map[int]map[string]time.Time = make(map[int]map[string]time.Time)
	expirations map[int]map[string]uint32    = make(map[int]map[string]uint32)
	handlers    map[int]*WmEventHandler      = make(map[int]*WmEventHandler)
	sendTypes   map[int]int                  = make(map[int]int)
	namesSynced map[int]bool                 = make(map[int]bool)
	passkeyWait map[int]bool                 = make(map[int]bool)
	presences   map[int]int                  = make(map[int]int)
	subscribed  map[int]map[types.JID]bool   = make(map[int]map[types.JID]bool)
	knownChats  map[int]map[string]bool      = make(map[int]map[string]bool)
	lookups     map[int]map[string]int64     = make(map[int]map[string]int64)
)

// keep in sync with enum AttachmentSendType in appconfig.h
var AttachmentSendAsDocument = 0
var AttachmentSendAsType = 1
var AttachmentSendAsSticker = 2

// keep in sync with enum FileStatus in protocol.h
var FileStatusNone = -1
var FileStatusNotDownloaded = 0
var FileStatusDownloaded = 1
var FileStatusDownloading = 2
var FileStatusDownloadFailed = 3

// sub-second sort offset passed to WmNewMessagesNotify, keep in sync with wmchat.h. a value
// 0-999 is used as is (history sync, from its message order id), live messages are placed after
// the chat's previous live message, and none uses a hash of the message id.
var SortOffsetLive = -1
var SortOffsetNone = -2

// keep in sync with enum Flag in status.h
var FlagNone = 0
var FlagOffline = (1 << 0)
var FlagConnecting = (1 << 1)
var FlagOnline = (1 << 2)
var FlagFetching = (1 << 3)
var FlagSending = (1 << 4)
var FlagUpdating = (1 << 5)
var FlagSyncing = (1 << 6)
var FlagAway = (1 << 7)

// keep in sync with enum NotifyType in wmchat.cpp
var NotifyDirect = 0
var NotifyCache = 1
var NotifySendCached = 2

func SaveMap[V any](path string, m map[string]V) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return gob.NewEncoder(f).Encode(m)
}

func LoadMap[V any](path string) (map[string]V, error) {
	f, err := os.Open(path)
	if err != nil {
		return make(map[string]V), err
	}
	defer f.Close()
	var m map[string]V
	if err := gob.NewDecoder(f).Decode(&m); err != nil {
		return make(map[string]V), err
	}
	return m, nil
}

func GetContactsStorePath(connPath string) string {
	return connPath + "/contacts.dat"
}

func GetSendersStorePath(connPath string) string {
	return connPath + "/senders.dat"
}

func GetExpirationsStorePath(connPath string) string {
	return connPath + "/expirations.dat"
}

func GetLookupsStorePath(connPath string) string {
	return connPath + "/lookups.dat"
}

func AddConn(conn *whatsmeow.Client, path string, sendType int) int {
	mx.Lock()
	var connId int = nextConnId
	nextConnId++
	clients[connId] = conn
	paths[connId] = path
	contacts[connId], _ = LoadMap[string](GetContactsStorePath(path))
	senders[connId], _ = LoadMap[string](GetSendersStorePath(path))
	states[connId] = None
	timeReads[connId] = make(map[string]time.Time)
	expirations[connId], _ = LoadMap[uint32](GetExpirationsStorePath(path))
	handlers[connId] = &WmEventHandler{connId}
	sendTypes[connId] = sendType
	namesSynced[connId] = false
	presences[connId] = -1
	subscribed[connId] = make(map[types.JID]bool)
	knownChats[connId] = make(map[string]bool)
	lookups[connId], _ = LoadMap[int64](GetLookupsStorePath(path))
	mx.Unlock()
	return connId
}

func RemoveConn(connId int) {
	mx.Lock()
	SaveMap(GetContactsStorePath(paths[connId]), contacts[connId])
	SaveMap(GetSendersStorePath(paths[connId]), senders[connId])
	SaveMap(GetExpirationsStorePath(paths[connId]), expirations[connId])
	SaveMap(GetLookupsStorePath(paths[connId]), lookups[connId])
	delete(clients, connId)
	delete(paths, connId)
	delete(contacts, connId)
	delete(senders, connId)
	delete(states, connId)
	delete(timeReads, connId)
	delete(expirations, connId)
	delete(handlers, connId)
	delete(sendTypes, connId)
	delete(namesSynced, connId)
	delete(presences, connId)
	delete(subscribed, connId)
	delete(knownChats, connId)
	delete(lookups, connId)
	mx.Unlock()
}

func GetClient(connId int) *whatsmeow.Client {
	mx.Lock()
	var client *whatsmeow.Client = clients[connId]
	mx.Unlock()
	return client
}

func GetHandler(connId int) *WmEventHandler {
	mx.Lock()
	var handler *WmEventHandler = handlers[connId]
	mx.Unlock()
	return handler
}

func GetPath(connId int) string {
	mx.Lock()
	var path string = paths[connId]
	mx.Unlock()
	return path
}

func GetSendType(connId int) int {
	mx.Lock()
	var sendType int = sendTypes[connId]
	mx.Unlock()
	return sendType
}

func GetState(connId int) State {
	mx.Lock()
	var state State = states[connId]
	mx.Unlock()
	return state
}

func SetState(connId int, status State) {
	mx.Lock()
	states[connId] = status
	mx.Unlock()
}

func SetPresence(connId int, isOnline int) {
	mx.Lock()
	presences[connId] = isOnline
	mx.Unlock()
}

func GetPresence(connId int) int {
	mx.Lock()
	var isOnline int = presences[connId]
	mx.Unlock()
	return isOnline
}

func AddSubscribed(connId int, jid types.JID) {
	mx.Lock()
	if subscribed[connId] != nil {
		subscribed[connId][jid] = true
	}
	mx.Unlock()
}

func GetSubscribed(connId int) []types.JID {
	mx.Lock()
	var jids []types.JID
	for jid := range subscribed[connId] {
		jids = append(jids, jid)
	}
	mx.Unlock()
	return jids
}

func SetPasskeyWait(connId int, isWait bool) {
	mx.Lock()
	passkeyWait[connId] = isWait
	mx.Unlock()
}

func GetPasskeyWait(connId int) bool {
	mx.Lock()
	var isWait bool = passkeyWait[connId]
	mx.Unlock()
	return isWait
}

func GetNamesSynced(connId int) bool {
	mx.Lock()
	var isNamesSynced bool = namesSynced[connId]
	mx.Unlock()
	return isNamesSynced
}

func SetNamesSynced(connId int, synced bool) {
	mx.Lock()
	namesSynced[connId] = synced
	mx.Unlock()
}

func HasContact(connId int, id string) bool {
	var ok bool
	mx.Lock()
	_, ok = contacts[connId][id]
	mx.Unlock()
	return ok
}

func AddContactName(connId int, id string, name string) {
	mx.Lock()
	if contacts[connId] == nil {
		contacts[connId] = make(map[string]string)
	}
	contacts[connId][id] = name
	mx.Unlock()
}

func GetContactName(connId int, id string) string {
	var name string
	var ok bool
	mx.Lock()
	name, ok = contacts[connId][id]
	mx.Unlock()
	if !ok {
		name = id
	}
	return name
}

func AddKnownChat(connId int, chatId string) {
	mx.Lock()
	if knownChats[connId] != nil {
		knownChats[connId][chatId] = true
	}
	mx.Unlock()
}

func GetKnownChats(connId int) []string {
	var chatIds []string
	mx.Lock()
	for chatId := range knownChats[connId] {
		chatIds = append(chatIds, chatId)
	}
	mx.Unlock()
	return chatIds
}

// time when to retry looking up name for a chat without a verified name
func GetLookupRetryTime(connId int, chatId string) int64 {
	mx.Lock()
	retryTime := lookups[connId][chatId]
	mx.Unlock()
	return retryTime
}

func SetLookupRetryTime(connId int, chatId string, retryTime int64) {
	mx.Lock()
	if lookups[connId] == nil {
		lookups[connId] = make(map[string]int64)
	}
	lookups[connId][chatId] = retryTime
	mx.Unlock()
}

func RemoveLookupRetryTime(connId int, chatId string) {
	mx.Lock()
	delete(lookups[connId], chatId)
	mx.Unlock()
}

func HasSender(connId int, id string) bool {
	var ok bool
	mx.Lock()
	_, ok = senders[connId][id]
	mx.Unlock()
	return ok
}

func AddSender(connId int, id string, name string) {
	mx.Lock()
	if senders[connId] == nil {
		senders[connId] = make(map[string]string)
	}
	senders[connId][id] = name
	mx.Unlock()
}

func GetAllSenders(connId int) map[string]string {
	allSenders := make(map[string]string)
	mx.Lock()
	allSenders = senders[connId]
	mx.Unlock()
	return allSenders
}

func RemoveSender(connId int, id string) {
	mx.Lock()
	if senders[connId] != nil {
		delete(senders[connId], id)
	}
	mx.Unlock()
}

func GetTimeRead(connId int, chatId string) time.Time {
	var timeRead time.Time
	var ok bool
	mx.Lock()
	timeRead, ok = timeReads[connId][chatId]
	mx.Unlock()
	if !ok {
		timeRead = time.Time{}
	}
	return timeRead
}

func SetTimeRead(connId int, chatId string, timeRead time.Time) {
	mx.Lock()
	if timeReads[connId] == nil {
		timeReads[connId] = make(map[string]time.Time)
	}
	timeReads[connId][chatId] = timeRead
	mx.Unlock()
}

func GetExpiration(connId int, chatId string) uint32 {
	var expiration uint32
	var ok bool
	mx.Lock()
	expiration, ok = expirations[connId][chatId]
	mx.Unlock()
	if !ok {
		expiration = 0
	}
	return expiration
}

func SetExpiration(connId int, chatId string, expiration uint32) {
	mx.Lock()
	defer mx.Unlock()
	chatExpirations, ok := expirations[connId]
	if !ok || chatExpirations[chatId] == expiration {
		return
	}
	LOG_TRACE(fmt.Sprintf("set expiration %s %d", chatId, expiration))
	chatExpirations[chatId] = expiration
}

// GetMessageExpiration returns the disappearing timer in a message's context
// info, if the sender included one.
func GetMessageExpiration(msg *waE2E.Message) (uint32, bool) {
	var expiration uint32
	found := false
	msg.ProtoReflect().Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Kind() != protoreflect.MessageKind || fd.IsList() || fd.IsMap() {
			return true
		}
		content, ok := v.Message().Interface().(interface{ GetContextInfo() *waE2E.ContextInfo })
		if !ok || content.GetContextInfo() == nil || content.GetContextInfo().Expiration == nil {
			return true
		}
		expiration = content.GetContextInfo().GetExpiration()
		found = true
		return false
	})
	return expiration, found
}

// download info
var downloadInfoVersion = 2 // bump version upon any struct change
type DownloadInfo struct {
	Version    int    `json:"Version_int"`
	Url        string `json:"Url_string"`
	DirectPath string `json:"DirectPath_string"`

	TargetPath string              `json:"TargetPath_string"`
	MediaKey   []byte              `json:"MediaKey_arraybyte"`
	MediaType  whatsmeow.MediaType `json:"MediaType_MediaType"`

	FileEncSha256 []byte `json:"FileEncSha256_arraybyte"`
	FileSha256    []byte `json:"FileSha256_arraybyte"`
}

func DownloadableMessageToFileId(client *whatsmeow.Client, msg whatsmeow.DownloadableMessage, targetPath string) string {
	var info DownloadInfo
	info.Version = downloadInfoVersion

	info.TargetPath = targetPath
	info.MediaKey = msg.GetMediaKey()
	info.FileEncSha256 = msg.GetFileEncSHA256()
	info.FileSha256 = msg.GetFileSHA256()

	info.MediaType = whatsmeow.GetMediaType(msg)
	if len(info.MediaType) == 0 {
		LOG_WARNING(fmt.Sprintf("unknown mediatype in msg %+v", msg))
		return ""
	}

	// store both url and direct path when available; media urls expire, so the direct path is
	// needed to re-download long after receipt (ex: after the profile tmp dir is cleared).
	urlable, ok := msg.(whatsmeow.DownloadableMessageWithURL)
	if ok && len(urlable.GetUrl()) > 0 {
		info.Url = urlable.GetUrl()
	}
	if len(msg.GetDirectPath()) > 0 {
		info.DirectPath = msg.GetDirectPath()
	}
	if len(info.Url) == 0 && len(info.DirectPath) == 0 {
		LOG_WARNING(fmt.Sprintf("url and path not present"))
		return ""
	}

	LOG_TRACE(fmt.Sprintf("fileInfo %#v", info))
	bytes, err := json.Marshal(info)
	if err != nil {
		LOG_WARNING(fmt.Sprintf("json encode failed"))
		return ""
	}

	str := string(bytes)
	LOG_TRACE(fmt.Sprintf("fileId %s", str))

	return str
}

func DownloadFromFileId(connId int, fileId string) (string, int) {
	LOG_TRACE(fmt.Sprintf("fileId %s", fileId))
	var info DownloadInfo
	if err := json.Unmarshal([]byte(fileId), &info); err != nil {
		LOG_WARNING(fmt.Sprintf("unmarshal fileId failed: %v", err))
		return "", FileStatusDownloadFailed
	}
	if info.Version != downloadInfoVersion {
		LOG_WARNING(fmt.Sprintf("unsupported version %d", info.Version))
		return "", FileStatusDownloadFailed
	}

	LOG_TRACE(fmt.Sprintf("fileInfo %#v", info))

	// get client
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return "", FileStatusDownloadFailed
	}

	targetPath := info.TargetPath
	filePath := ""
	fileStatus := FileStatusNone

	// download if not yet present
	if _, statErr := os.Stat(targetPath); os.IsNotExist(statErr) {
		LOG_TRACE(fmt.Sprintf("download new %#v", targetPath))
		CWmSetStatus(connId, FlagFetching)

		data, err := DownloadFromFileInfo(client, info)
		if err != nil {
			LOG_WARNING(fmt.Sprintf("download error %#v", err))
			fileStatus = FileStatusDownloadFailed
		} else {
			file, err := os.Create(targetPath)
			if err != nil {
				LOG_WARNING(fmt.Sprintf("create error %#v", err))
				fileStatus = FileStatusDownloadFailed
			} else {
				defer file.Close()
				_, err = file.Write(data)
				if err != nil {
					LOG_WARNING(fmt.Sprintf("write error %#v", err))
					fileStatus = FileStatusDownloadFailed
				} else {
					LOG_TRACE(fmt.Sprintf("download ok"))
					filePath = targetPath
					fileStatus = FileStatusDownloaded
				}
			}
		}
		CWmClearStatus(connId, FlagFetching)
	} else {
		LOG_TRACE(fmt.Sprintf("download cached %#v", targetPath))
		filePath = targetPath
		fileStatus = FileStatusDownloaded
	}

	return filePath, fileStatus
}

func DownloadFromFileInfo(client *whatsmeow.Client, info DownloadInfo) ([]byte, error) {
	ctx := context.TODO()
	if len(info.FileEncSha256) == 0 && len(info.MediaKey) > 0 {
		// unencrypted media (e.g. channels), same check as whatsmeow Download()
		LOG_TRACE("download unencrypted media, ignore media key")
		info.MediaKey = nil
	}
	var err error = whatsmeow.ErrNoURLPresent
	if len(info.Url) > 0 {
		LOG_TRACE(fmt.Sprintf("download url: %s", info.Url))
		var data []byte
		data, err = client.DownloadMediaWithUrl(ctx, info.Url, info.MediaKey, info.MediaType, info.FileEncSha256, info.FileSha256)
		if err == nil {
			return data, nil
		}
		// media urls expire; fall through to direct path if available
		LOG_WARNING(fmt.Sprintf("download url error %#v", err))
	}
	if len(info.DirectPath) > 0 {
		LOG_TRACE(fmt.Sprintf("download directpath: %s", info.DirectPath))
		return client.DownloadMediaWithPath(ctx, info.DirectPath, info.FileEncSha256, info.FileSha256, info.MediaKey, info.MediaType, whatsmeow.GetMMSType(info.MediaType), false)
	}
	return nil, err
}

// utils
func ShowImage(path string) {
	CWmShowImage(path) // uses qr_open_command if set
}

func GetOSName() string {
	switch runtime.GOOS {
	case "linux":
		return "Linux"
	case "darwin":
		return "Mac OS"
	default:
		return "Linux"
	}
}

func GetClientDisplayName() string {
	return "Firefox (" + GetOSName() + ")"
}

func GetPhoneNumberFromPath(path string) string {
	profileDirName := filepath.Base(filepath.Clean(path)) // e.g. "WhatsAppMd_+6511111111"
	lastUnderscoreIndex := strings.LastIndex(profileDirName, "_")
	if lastUnderscoreIndex != -1 && lastUnderscoreIndex+1 < len(profileDirName) {
		return profileDirName[lastUnderscoreIndex+1:]
	}
	return ""
}

func GetConfigOrEnvFlag(envVarName string) bool {
	configParamName := strings.ToLower(envVarName)
	isConfigSet := CWmAppConfigGetNum(configParamName)
	if IntToBool(isConfigSet) {
		return true
	}

	_, isEnvSet := os.LookupEnv(envVarName)
	if isEnvSet {
		CWmAppConfigSetNum(configParamName, 1)
		return true
	}

	return false
}

// auth methods, same values as SetupUtil::AuthMethod
const (
	AuthMethodQrImage    = 1
	AuthMethodQrTerminal = 2
	AuthMethodCode       = 3
)

func PromptAuthMethod(connId int) int {
	return CWmPromptAuthMethod(connId)
}

func ShowQrTerminal(code string) {
	var buf bytes.Buffer
	qrterminal.GenerateHalfBlock(code, qrterminal.L, &buf)
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	cols := 0
	for _, line := range lines {
		cols = max(cols, utf8.RuneCountInString(line))
	}
	LOG_DEBUG(fmt.Sprintf("qr terminal %dx%d len %d", cols, len(lines), len(code)))
	fmt.Print(buf.String())
}

func BoolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func IntToBool(i int) bool {
	return i != 0
}

func StringToInt(s string) int {
	i, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return i
}

func SanitizeName(text string) string {
	newText := strings.ReplaceAll(text, "\n", " ")
	if newText != text {
		LOG_DEBUG(fmt.Sprintf("sanitized '%s' -> '%s'", text, newText))
	}
	return newText
}

// Convert Jid to string without any mapping, use with care!
func StrFromJid(jid types.JID) string {
	return jid.User + "@" + jid.Server
}

// Check if self id
func IsSelfUser(client *whatsmeow.Client, userId string) bool {
	if client == nil || client.Store.ID == nil {
		return false
	}
	return (StrFromJid(*client.Store.ID) == userId) || (StrFromJid(client.Store.LID) == userId)
}

// Check if self chat
func IsSelfChat(client *whatsmeow.Client, chatId string) bool {
	if client == nil || client.Store.ID == nil {
		return false
	}
	return (StrFromJid(*client.Store.ID) == chatId)
}

// Get chat id
func GetChatId(client *whatsmeow.Client, chatJid *types.JID, senderJid *types.JID) string {
	if chatJid == nil {
		LOG_WARNING(fmt.Sprintf("chatJid is nil\n%s", string(debug.Stack())))
		return ""
	} else if chatJid.Server == types.BroadcastServer && chatJid.User == "status" {
		// place status messages under a dedicated chat
		return StrFromJid(*chatJid)
	} else if chatJid.Server == types.BroadcastServer && chatJid.User != "status" {
		if senderJid != nil {
			userId := GetUserId(client, nil, senderJid)
			if client.Store.ID != nil && userId == StrFromJid(*client.Store.ID) {
				// place broadcast message from self under the broadcast list chat
				return StrFromJid(*chatJid)
			} else {
				// place broadcast messages under corresponding sender, not a dedicated 'broadcast' chat
				// i.e. intentional fall-through to second argument
				return userId
			}
		} else {
			// @todo: consider if we need to avoid this scenario
		}
	} else if chatJid.Server == types.HiddenUserServer {
		// try map lid chat id to phone number based
		ctx := context.TODO()
		if pChatJid, _ := client.Store.LIDs.GetPNForLID(ctx, *chatJid); !pChatJid.IsEmpty() {
			return StrFromJid(pChatJid)
		}
	}

	// fall back to plain chatJid
	return StrFromJid(*chatJid)
}

// Get user id
func GetUserId(client *whatsmeow.Client, chatJid *types.JID, userJid *types.JID) string {
	if userJid == nil {
		LOG_WARNING(fmt.Sprintf("userJid is nil\n%s", string(debug.Stack())))
		return ""
	} else if chatJid != nil && chatJid.Server == types.GroupServer {
		// use sender jid as-is in group
		return StrFromJid(*userJid)
	} else if userJid.Server == types.HiddenUserServer {
		// try map lid sender id to phone number based
		ctx := context.TODO()
		if pUserJid, _ := client.Store.LIDs.GetPNForLID(ctx, *userJid); !pUserJid.IsEmpty() {
			return StrFromJid(pUserJid)
		}
	}

	// fall back to plain senderJid
	return StrFromJid(*userJid)
}

// Subscribe user presence
func SubscribeUserPresence(client *whatsmeow.Client, userJid types.JID) error {
	// whatsapp ignores presence subscriptions addressed to a phone number based jid,
	// so address the lid when known. presence updates arrive from the lid either way.
	ctx := context.TODO()
	if userJid.Server == types.DefaultUserServer {
		if lidJid, err := client.Store.LIDs.GetLIDForPN(ctx, userJid); err == nil && !lidJid.IsEmpty() {
			userJid = lidJid.ToNonAD()
		}
	}

	return client.SubscribePresence(ctx, userJid)
}

// Check if read
func IsRead(isSyncRead bool, isSelfChat bool, fromMe bool, timeSent time.Time, timeRead time.Time) bool {
	// consider message read:
	// - during initial sync for chats with no unread messages
	// - in self chat / saved messages
	// - from others and timeSent <= timeRead i.e.. !timeSent.After(timeRead)
	return isSyncRead || isSelfChat || (!fromMe && !timeSent.After(timeRead))
}

func ParseWebMessageInfo(selfJid types.JID, chatJid types.JID, webMsg *waWeb.WebMessageInfo) *types.MessageInfo {
	info := types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:     chatJid,
			IsFromMe: webMsg.GetKey().GetFromMe(),
			IsGroup:  chatJid.Server == types.GroupServer,
		},
		ID:        webMsg.GetKey().GetID(),
		PushName:  webMsg.GetPushName(),
		Timestamp: time.Unix(int64(webMsg.GetMessageTimestamp()), 0),
	}
	if info.IsFromMe {
		info.Sender = selfJid
	} else if webMsg.GetParticipant() != "" {
		info.Sender, _ = types.ParseJID(webMsg.GetParticipant())
	} else if webMsg.GetKey().GetParticipant() != "" {
		info.Sender, _ = types.ParseJID(webMsg.GetKey().GetParticipant())
	} else {
		info.Sender = chatJid
	}
	if info.Sender.IsEmpty() {
		return nil
	}
	return &info
}

func SliceIndex(list []string, value string, defaultValue int) int {
	index := slices.Index(list, value)
	if index == -1 {
		index = defaultValue
	}
	return index
}

func ExtensionByType(mimeType string, defaultExt string) string {
	ext := defaultExt
	exts, extErr := mime.ExtensionsByType(mimeType)
	if extErr == nil && len(exts) > 0 {
		// prefer common extensions over less common (.jpe, etc) returned by mime library
		preferredExts := []string{".jpg", ".jpeg"}
		sort.Slice(exts, func(i, j int) bool {
			return SliceIndex(preferredExts, exts[i], math.MaxInt32) < SliceIndex(preferredExts, exts[j], math.MaxInt32)
		})
		ext = exts[0]
	}

	return ext
}

// thumbnails shown by the recipient's app until the media is downloaded
const thumbnailMaxSize = 72
const thumbnailMaxPixels = 40000000
const thumbnailToolTimeout = 5 * time.Second

var thumbnailToolsOnce sync.Once
var ffmpegPath string
var ffprobePath string

func ScaledSize(width int, height int, maxSize int) (int, int) {
	if (width <= maxSize) && (height <= maxSize) {
		return width, height
	}

	if width >= height {
		return maxSize, max(1, height*maxSize/width)
	}

	return max(1, width*maxSize/height), maxSize
}

// image thumbnail by nearest neighbour scaling, transparency drawn on white
func EncodeJpegThumbnail(img image.Image) []byte {
	bounds := img.Bounds()
	srcWidth, srcHeight := bounds.Dx(), bounds.Dy()
	if (srcWidth <= 0) || (srcHeight <= 0) {
		return nil
	}

	width, height := ScaledSize(srcWidth, srcHeight, thumbnailMaxSize)
	thumbImg := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			r, g, b, a := img.At(bounds.Min.X+(x*srcWidth/width), bounds.Min.Y+(y*srcHeight/height)).RGBA()
			thumbImg.Set(x, y, color.RGBA{uint8((r + 0xffff - a) >> 8), uint8((g + 0xffff - a) >> 8),
				uint8((b + 0xffff - a) >> 8), 0xff})
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, thumbImg, &jpeg.Options{Quality: 75}); err != nil {
		LOG_WARNING(fmt.Sprintf("thumbnail encode err %#v", err))
		return nil
	}

	return buf.Bytes()
}

// image thumbnail and size, for formats supported by go (jpeg, png, gif)
func GetImageThumbnail(data []byte) ([]byte, uint32, uint32) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		LOG_DEBUG(fmt.Sprintf("image thumbnail unsupported format %#v", err))
		return nil, 0, 0
	}

	if (config.Width <= 0) || (config.Height <= 0) || (config.Width > thumbnailMaxPixels/config.Height) {
		LOG_DEBUG(fmt.Sprintf("image thumbnail skipped size %dx%d", config.Width, config.Height))
		return nil, 0, 0
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		LOG_WARNING(fmt.Sprintf("image thumbnail decode err %#v", err))
		return nil, uint32(config.Width), uint32(config.Height)
	}

	return EncodeJpegThumbnail(img), uint32(config.Width), uint32(config.Height)
}

// video thumbnail, size and duration, using ffmpeg and ffprobe if present (looked up once)
func GetVideoThumbnail(filePath string) ([]byte, uint32, uint32, uint32) {
	thumbnailToolsOnce.Do(func() {
		ffmpegPath, _ = exec.LookPath("ffmpeg")
		ffprobePath, _ = exec.LookPath("ffprobe")
		LOG_DEBUG(fmt.Sprintf("video thumbnail ffmpeg '%s' ffprobe '%s'", ffmpegPath, ffprobePath))
	})

	if (len(ffmpegPath) == 0) || (len(ffprobePath) == 0) {
		return nil, 0, 0, 0
	}

	// display size, i.e. swapped for videos rotated by 90 or 270 degrees
	ctx, cancel := context.WithTimeout(context.Background(), thumbnailToolTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, ffprobePath, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height:stream_side_data=rotation:format=duration", "-of", "json",
		filePath).Output()
	if err != nil {
		LOG_WARNING(fmt.Sprintf("video thumbnail ffprobe err %#v", err))
		return nil, 0, 0, 0
	}

	var probe struct {
		Streams []struct {
			Width        int `json:"width"`
			Height       int `json:"height"`
			SideDataList []struct {
				Rotation int `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if (json.Unmarshal(out, &probe) != nil) || (len(probe.Streams) == 0) ||
		(probe.Streams[0].Width <= 0) || (probe.Streams[0].Height <= 0) {
		LOG_WARNING("video thumbnail ffprobe unexpected output")
		return nil, 0, 0, 0
	}

	width, height := probe.Streams[0].Width, probe.Streams[0].Height
	for _, sideData := range probe.Streams[0].SideDataList {
		if (sideData.Rotation % 180) != 0 {
			width, height = height, width
			break
		}
	}

	var seconds uint32 = 0
	if duration, durErr := strconv.ParseFloat(probe.Format.Duration, 64); (durErr == nil) && (duration > 0) {
		seconds = uint32(math.Round(duration))
	}

	// first frame, scaled by ffmpeg (which applies rotation)
	thumbWidth, thumbHeight := ScaledSize(width, height, thumbnailMaxSize)
	frame, err := exec.CommandContext(ctx, ffmpegPath, "-nostdin", "-v", "error", "-i", filePath,
		"-frames:v", "1", "-vf", fmt.Sprintf("scale=%d:%d", thumbWidth, thumbHeight),
		"-f", "image2pipe", "-c:v", "mjpeg", "-q:v", "6", "-").Output()
	if (err != nil) || (len(frame) < 2) || (frame[0] != 0xff) || (frame[1] != 0xd8) {
		LOG_WARNING(fmt.Sprintf("video thumbnail ffmpeg err %#v", err))
		return nil, uint32(width), uint32(height), seconds
	}

	return frame, uint32(width), uint32(height), seconds
}

// logger
type ncLogger struct{}

func (s *ncLogger) Debugf(msg string, args ...interface{}) {
	LOG_TRACE(fmt.Sprintf("whatsmeow %s", fmt.Sprintf(msg, args...)))
}

func (s *ncLogger) Infof(msg string, args ...interface{}) {
	LOG_INFO(fmt.Sprintf("whatsmeow %s", fmt.Sprintf(msg, args...)))
}

func (s *ncLogger) Warnf(msg string, args ...interface{}) {
	LOG_WARNING(fmt.Sprintf("whatsmeow %s", fmt.Sprintf(msg, args...)))
}

func (s *ncLogger) Errorf(msg string, args ...interface{}) {
	LOG_ERROR(fmt.Sprintf("whatsmeow %s", fmt.Sprintf(msg, args...)))
}

func (s *ncLogger) Sub(mod string) waLog.Logger {
	return s
}

func NcLogger() waLog.Logger {
	return &ncLogger{}
}

// loggable
type ncSignalLogger struct{}

func (s *ncSignalLogger) Debug(caller, msg string) {
	LOG_DEBUG(fmt.Sprintf("whatsmeow %s", fmt.Sprintf("%s %s", caller, msg)))
}

func (s *ncSignalLogger) Info(caller, msg string) {
	LOG_INFO(fmt.Sprintf("whatsmeow %s", fmt.Sprintf("%s %s", caller, msg)))
}

func (s *ncSignalLogger) Warning(caller, msg string) {
	LOG_WARNING(fmt.Sprintf("whatsmeow %s", fmt.Sprintf("%s %s", caller, msg)))
}

func (s *ncSignalLogger) Error(caller, msg string) {
	LOG_ERROR(fmt.Sprintf("whatsmeow %s", fmt.Sprintf("%s %s", caller, msg)))
}

func (s *ncSignalLogger) Configure(ss string) {
}

// event handling
type WmEventHandler struct {
	connId int
}

func (handler *WmEventHandler) HandleEvent(rawEvt interface{}) {
	switch evt := rawEvt.(type) {

	case *events.AppStateSyncComplete:
		// this happens after initial logon via QR code
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		if evt.Name == appstate.WAPatchCriticalBlock {
			LOG_TRACE("AppStateSyncComplete WAPatchCriticalBlock")
			handler.HandleConnected()
		} else if evt.Name == appstate.WAPatchRegular {
			LOG_TRACE("AppStateSyncComplete WAPatchRegular")
			handler.HandleSyncContacts()
		}

	case *events.PushNameSetting:
		// send presence when the pushname is changed remotely
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleConnected()

	case *events.PushName:
		// other device changed our friendly name
		LOG_TRACE(fmt.Sprintf("%#v", evt))

	case *events.Connected:
		// connected
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleConnected()
		SetState(handler.connId, Connected)
		CWmSetStatus(handler.connId, FlagOnline)
		CWmClearStatus(handler.connId, FlagConnecting)

	case *events.Disconnected:
		// disconnected
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		CWmClearStatus(handler.connId, FlagOnline)

	case *events.StreamReplaced:
		// TODO: find out when exactly this happens and how to handle it
		LOG_TRACE(fmt.Sprintf("%#v", evt))

	case *events.Message:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleMessage(evt.Info, evt.Message, false /*isSyncRead*/, SortOffsetLive)

	case *events.UndecryptableMessage:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleUndecryptableMessage(evt)

	case *events.Receipt:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleReceipt(evt)

	case *events.Presence:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandlePresence(evt)

	case *events.ChatPresence:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleChatPresence(evt)

	case *events.HistorySync:
		// This happens after initial logon via QR code (after AppStateSyncComplete)
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleHistorySync(evt)

	case *events.AppState:
		LOG_TRACE(fmt.Sprintf("%#v - %#v / %#v", evt, evt.Index, evt.SyncActionValue))

	case *events.LoggedOut:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleLoggedOut()

	case *events.QR:
		// handled in WmLogin
		LOG_TRACE(fmt.Sprintf("%#v", evt))

	case *events.PairSuccess:
		LOG_TRACE(fmt.Sprintf("%#v", evt))

	case *events.JoinedGroup:
		LOG_TRACE(fmt.Sprintf("%#v", evt))

	case *events.NewsletterJoin:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		AddNewsletterContact(handler.connId, &evt.NewsletterMetadata, NotifyDirect)
		UpdateNewsletterMute(handler.connId, &evt.NewsletterMetadata)

	case *events.OfflineSyncCompleted:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleSyncContacts()

	case *events.GroupInfo:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleGroupInfo(evt)

	case *events.DeleteChat:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleDeleteChat(evt)

	case *events.Mute:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleMute(evt)

	case *events.Archive:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleArchive(evt)

	case *events.Pin:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandlePin(evt)

	case *events.ClientOutdated:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleClientOutdated()

	case *events.DeleteForMe:
		LOG_TRACE(fmt.Sprintf("%#v", evt))
		handler.HandleDeleteForMe(evt)

	default:
		LOG_TRACE(fmt.Sprintf("Event type not handled: %#v", rawEvt))
	}
}

func (handler *WmEventHandler) HandleConnected() {
	LOG_TRACE(fmt.Sprintf("HandleConnected"))
	var client *whatsmeow.Client = GetClient(handler.connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}

	if len(client.Store.PushName) == 0 {
		return
	}

	// whatsapp drops own presence and presence subscriptions when the connection is lost,
	// so restore them after (re)connect, otherwise contact status stays stale until restart.
	isOnline := GetPresence(handler.connId)
	if isOnline != -1 {
		SendPresence(handler.connId, client, isOnline)
	}

	jids := GetSubscribed(handler.connId)
	if len(jids) > 0 {
		LOG_TRACE(fmt.Sprintf("resubscribe presence of %d users", len(jids)))
		for _, jid := range jids {
			err := SubscribeUserPresence(client, jid)
			if err != nil {
				LOG_WARNING(fmt.Sprintf("resubscribe presence error %#v", err))
			}
		}
	}
}

func (handler *WmEventHandler) HandleReceipt(receipt *events.Receipt) {
	if receipt.Type == events.ReceiptTypeRead || receipt.Type == events.ReceiptTypeReadSelf {
		LOG_TRACE(fmt.Sprintf("%#v was read by %s at %s", receipt.MessageIDs, receipt.SourceString(), receipt.Timestamp))
		connId := handler.connId
		var client *whatsmeow.Client = GetClient(connId)
		if client == nil {
			LOG_WARNING("client is nil")
			return
		}
		chatId := GetChatId(client, &receipt.MessageSource.Chat, nil)
		isRead := true
		for _, msgId := range receipt.MessageIDs {
			LOG_TRACE(fmt.Sprintf("Call CWmNewMessageStatusNotify"))
			CWmNewMessageStatusNotify(connId, chatId, msgId, BoolToInt(isRead))
		}
	} else if receipt.Type == types.ReceiptTypePlayed || receipt.Type == types.ReceiptTypePlayedSelf {
		// played receipts are sent for view-once media and for voice notes; treat both as read.
		connId := handler.connId
		var client *whatsmeow.Client = GetClient(connId)
		if client == nil {
			LOG_WARNING("client is nil")
			return
		}
		chatId := GetChatId(client, &receipt.MessageSource.Chat, nil)
		isRead := true
		for _, msgId := range receipt.MessageIDs {
			LOG_TRACE(fmt.Sprintf("Call CWmNewMessageStatusNotify"))
			CWmNewMessageStatusNotify(connId, chatId, msgId, BoolToInt(isRead))
		}
	}
}

func (handler *WmEventHandler) HandleUndecryptableMessage(evt *events.UndecryptableMessage) {
	if evt.UnavailableType != events.UnavailableTypeViewOnce {
		LOG_TRACE(fmt.Sprintf("UndecryptableMessage type %q ignore", evt.UnavailableType))
		return
	}

	connId := handler.connId
	var client *whatsmeow.Client = GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}

	messageInfo := evt.Info
	chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
	msgId := messageInfo.ID
	fromMe := messageInfo.IsFromMe
	senderId := GetUserId(client, &messageInfo.Chat, &messageInfo.Sender)
	isSelfChat := IsSelfChat(client, chatId)
	timeSent := int(messageInfo.Timestamp.Unix())
	isRead := IsRead(false /*isSyncRead*/, isSelfChat, fromMe, messageInfo.Timestamp, GetTimeRead(connId, chatId))

	// WhatsApp does not relay view-once content to companion devices; show an informational
	// message similar to WhatsApp Web's so the user knows what arrived and where to view it.
	text := "[View once restricted to phone]"

	handler.ProcessMessageInfo(messageInfo)

	sortOffset := SortOffsetLive
	LOG_TRACE(fmt.Sprintf("Call CWmNewMessagesNotify %s: view once placeholder", chatId))
	CWmNewMessagesNotify(connId, chatId, msgId, senderId, text, BoolToInt(fromMe), "" /*quotedId*/, "" /*fileId*/, "" /*filePath*/, FileStatusNone, timeSent,
		BoolToInt(isRead), BoolToInt(false) /*isEdited*/, sortOffset)
}

func (handler *WmEventHandler) HandlePresence(presence *events.Presence) {
	if presence.From.Server != types.GroupServer {
		connId := handler.connId
		var client *whatsmeow.Client = GetClient(connId)
		if client == nil {
			LOG_WARNING("client is nil")
			return
		}
		userId := GetUserId(client, nil, &presence.From)
		isOnline := !presence.Unavailable
		timeSeen := int(presence.LastSeen.Unix())
		LOG_TRACE(fmt.Sprintf("Call CWmNewStatusNotify"))
		CWmNewStatusNotify(connId, userId, BoolToInt(isOnline), timeSeen)
	}
}

func (handler *WmEventHandler) HandleChatPresence(chatPresence *events.ChatPresence) {
	connId := handler.connId
	var client *whatsmeow.Client = GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}
	chatId := GetChatId(client, &chatPresence.MessageSource.Chat, &chatPresence.MessageSource.Sender)
	userId := GetUserId(client, &chatPresence.MessageSource.Chat, &chatPresence.MessageSource.Sender)
	isTyping := (chatPresence.State == types.ChatPresenceComposing)
	LOG_TRACE(fmt.Sprintf("Call CWmNewTypingNotify"))
	CWmNewTypingNotify(connId, chatId, userId, BoolToInt(isTyping))
}

func (handler *WmEventHandler) HandleHistorySync(historySync *events.HistorySync) {
	var client *whatsmeow.Client = GetClient(handler.connId)
	if client == nil || client.Store.ID == nil {
		LOG_WARNING("client or Store.ID is nil")
		return
	}
	selfJid := *client.Store.ID

	LOG_TRACE(fmt.Sprintf("HandleHistorySync SyncType %s Progress %d",
		historySync.Data.GetSyncType().String(), historySync.Data.GetProgress()))

	if historySync.Data.GetProgress() < 98 {
		LOG_TRACE("Set Syncing")
		CWmSetStatus(handler.connId, FlagSyncing)
	}

	conversations := historySync.Data.GetConversations()
	for _, conversation := range conversations {
		LOG_TRACE(fmt.Sprintf("HandleHistorySync Conversation %#v", *conversation))

		chatJid, _ := types.ParseJID(conversation.GetID())

		isUnread := 0
		lastMessageTime := 0

		isSyncRead := (conversation.GetUnreadCount() == 0)
		hasMessages := false
		syncMessages := conversation.GetMessages()
		for _, syncMessage := range syncMessages {
			webMessageInfo := syncMessage.Message
			messageInfo := ParseWebMessageInfo(selfJid, chatJid, webMessageInfo)
			message := webMessageInfo.GetMessage()

			if (messageInfo == nil) || (message == nil) {
				continue
			}

			// history sync is not delivered in send order, but carries an order id that increases in
			// send order, so use it for the sub-second part of the sort key (see SortOffsetLive)
			sortOffset := SortOffsetNone
			if syncMessage.MsgOrderID != nil {
				sortOffset = int(syncMessage.GetMsgOrderID() % 1000)
			}

			handler.HandleMessage(*messageInfo, message, isSyncRead, sortOffset)
			hasMessages = true

			messageTime := int(messageInfo.Timestamp.Unix())
			if messageTime > lastMessageTime {
				lastMessageTime = messageTime
			}
		}

		chatId := GetChatId(client, &chatJid, nil)

		// must stay after the message loop: history messages (incl. EPHEMERAL_SETTING) come
		// newest first and can leave an outdated timer, the conversation value is authoritative
		if conversation.EphemeralExpiration != nil {
			SetExpiration(handler.connId, chatId, conversation.GetEphemeralExpiration())
		}

		if hasMessages {
			isMuted := false
			isPinned := false
			isArchived := conversation.GetArchived()
			ctx := context.TODO()
			settings, setErr := client.Store.ChatSettings.GetChatSettings(ctx, chatJid)
			if setErr != nil {
				LOG_WARNING(fmt.Sprintf("Get chat settings failed %#v", setErr))
			}
			// App state stores settings under LID JID, try that if phone JID lookup missed
			if !settings.Found && chatJid.Server == types.DefaultUserServer {
				if lidJid, err := client.Store.LIDs.GetLIDForPN(ctx, chatJid); err == nil && !lidJid.IsEmpty() {
					settings, setErr = client.Store.ChatSettings.GetChatSettings(ctx, lidJid)
					if setErr != nil {
						LOG_WARNING(fmt.Sprintf("Get chat settings by LID failed %#v", setErr))
					}
				}
			}
			if settings.Found {
				mutedUntil := settings.MutedUntil.Unix()
				isMuted = (mutedUntil == -1) || (mutedUntil > time.Now().Unix())
				isPinned = settings.Pinned
				isArchived = isArchived || settings.Archived
			} else {
				LOG_DEBUG(fmt.Sprintf("Chat settings not found %s", chatId))
			}

			LOG_TRACE(fmt.Sprintf("Call CWmNewChatsNotify %s muted=%t pinned=%t archived=%t",
				chatId, isMuted, isPinned, isArchived))
			CWmNewChatsNotify(handler.connId, chatId, isUnread, BoolToInt(isMuted), BoolToInt(isPinned), BoolToInt(isArchived), lastMessageTime)
			AddKnownChat(handler.connId, chatId)
		} else {
			LOG_TRACE(fmt.Sprintf("Skip CWmNewChatsNotify %s %d", chatId, len(syncMessages)))
		}

	}

	if historySync.Data.GetProgress() == 100 {
		LOG_TRACE("Clear Syncing")
		CWmClearStatus(handler.connId, FlagSyncing)
	}
}

func (handler *WmEventHandler) HandleGroupInfo(groupInfo *events.GroupInfo) {
	connId := handler.connId
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}
	chatId := GetChatId(client, &groupInfo.JID, nil)

	if groupInfo.Ephemeral != nil {
		SetExpiration(connId, chatId, groupInfo.Ephemeral.DisappearingTimer)
	}

	// sender is optional (parsed from an optional "participant" attribute), and is
	// legitimately nil for group changes not attributed to a participant
	senderJidStr := ""
	if groupInfo.Sender != nil {
		if userId := GetUserId(client, &groupInfo.JID, groupInfo.Sender); userId != chatId {
			senderJidStr = userId
		}
	}

	// text
	text := ""
	if groupInfo.Name != nil {
		// Group name change
		if senderJidStr == "" {
			senderJidStr = chatId
		}

		groupName := *groupInfo.Name
		text = "[Changed group name to " + groupName.Name + "]"
	} else if len(groupInfo.Join) > 0 {
		// Group member joined
		if (len(groupInfo.Join) == 1) && ((senderJidStr == "") || (senderJidStr == GetUserId(client, &groupInfo.JID, &groupInfo.Join[0]))) {
			senderJidStr = GetUserId(client, &groupInfo.JID, &groupInfo.Join[0])
			text = "[Joined]"
		} else {
			if senderJidStr == "" {
				senderJidStr = GetChatId(client, &groupInfo.JID, nil)
			}

			joined := ""
			for _, jid := range groupInfo.Join {
				if joined != "" {
					joined += ", "
				}

				joined += GetContactName(connId, GetUserId(client, nil, &jid))
			}

			text = "[Added " + joined + "]"
		}
	} else if len(groupInfo.Leave) > 0 {
		// Group member left
		if (len(groupInfo.Leave) == 1) && ((senderJidStr == "") || (senderJidStr == GetUserId(client, &groupInfo.JID, &groupInfo.Leave[0]))) {
			senderJidStr = GetUserId(client, &groupInfo.JID, &groupInfo.Leave[0])
			fromMe := IsSelfUser(client, senderJidStr)
			if !fromMe {
				text = "[Left]"
			}
		} else {
			if senderJidStr == "" {
				senderJidStr = GetChatId(client, &groupInfo.JID, nil)
			}

			left := ""
			for _, jid := range groupInfo.Leave {
				if left != "" {
					left += ", "
				}

				left += GetContactName(connId, GetUserId(client, nil, &jid))
			}

			text = "[Removed " + left + "]"
		}
	}

	if text == "" {
		LOG_TRACE(fmt.Sprintf("HandleGroupInfo ignore"))
		return
	} else {
		LOG_TRACE(fmt.Sprintf("HandleGroupInfo notify"))
	}

	// context
	quotedId := ""

	// file id, path and status
	fileId := ""
	filePath := ""
	fileStatus := FileStatusNone

	// general
	timeSent := int(groupInfo.Timestamp.Unix())
	msgId := strconv.Itoa(timeSent) // group info updates do not have msg id
	sortOffset := SortOffsetLive
	fromMe := IsSelfUser(client, senderJidStr)
	senderId := senderJidStr
	isSelfChat := IsSelfChat(client, chatId)
	isSyncRead := false
	isRead := IsRead(isSyncRead, isSelfChat, fromMe, groupInfo.Timestamp, GetTimeRead(connId, chatId))
	isEdited := false

	// reset typing if needed
	ResetTypingStatus(connId, chatId, senderId, fromMe, isSyncRead)

	LOG_TRACE(fmt.Sprintf("Call CWmNewMessagesNotify %s: %s", chatId, text))
	CWmNewMessagesNotify(connId, chatId, msgId, senderId, text, BoolToInt(fromMe), quotedId, fileId, filePath, fileStatus, timeSent,
		BoolToInt(isRead), BoolToInt(isEdited), sortOffset)
}

func (handler *WmEventHandler) HandleDeleteChat(deleteChat *events.DeleteChat) {
	connId := handler.connId
	var client *whatsmeow.Client = GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}
	chatId := GetChatId(client, &deleteChat.JID, nil)

	LOG_TRACE(fmt.Sprintf("Call CWmDeleteChatNotify %s", chatId))
	CWmDeleteChatNotify(connId, chatId)
}

func (handler *WmEventHandler) HandleMute(mute *events.Mute) {
	connId := handler.connId
	var client *whatsmeow.Client = GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}
	chatId := GetChatId(client, &mute.JID, nil)
	muteAction := mute.Action
	if muteAction == nil {
		LOG_WARNING(fmt.Sprintf("mute event missing mute action"))
		return
	}

	isMuted := muteAction.GetMuted()

	LOG_TRACE(fmt.Sprintf("Call CWmUpdateMuteNotify %s %s", chatId, strconv.FormatBool(isMuted)))
	CWmUpdateMuteNotify(connId, chatId, BoolToInt(isMuted))
}

func (handler *WmEventHandler) HandleArchive(archive *events.Archive) {
	connId := handler.connId
	var client *whatsmeow.Client = GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}
	chatId := GetChatId(client, &archive.JID, nil)
	archiveAction := archive.Action
	if archiveAction == nil {
		LOG_WARNING(fmt.Sprintf("archive event missing archive action"))
		return
	}

	isArchived := archiveAction.GetArchived()

	LOG_TRACE(fmt.Sprintf("Call CWmUpdateArchivedNotify %s %t", chatId, isArchived))
	CWmUpdateArchivedNotify(connId, chatId, BoolToInt(isArchived))
}

func (handler *WmEventHandler) HandlePin(pin *events.Pin) {
	connId := handler.connId
	var client *whatsmeow.Client = GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}
	chatId := GetChatId(client, &pin.JID, nil)
	pinAction := pin.Action
	if pinAction == nil {
		LOG_WARNING(fmt.Sprintf("pin event missing pin action"))
		return
	}

	isPinned := pinAction.GetPinned()
	timePinned := int(pin.Timestamp.Unix())

	LOG_TRACE(fmt.Sprintf("Call CWmUpdatePinNotify %s %s %d", chatId, strconv.FormatBool(isPinned), timePinned))
	CWmUpdatePinNotify(connId, chatId, BoolToInt(isPinned), timePinned)
}

func (handler *WmEventHandler) HandleClientOutdated() {
	connId := handler.connId
	LOG_WARNING(fmt.Sprintf("Client Outdated"))
	SetState(connId, Outdated)
}

func (handler *WmEventHandler) HandleDeleteForMe(deleteForMe *events.DeleteForMe) {
	connId := handler.connId
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}
	chatId := GetChatId(client, &deleteForMe.ChatJID, nil)
	msgId := deleteForMe.MessageID
	LOG_TRACE(fmt.Sprintf("Call CWmDeleteMessageNotify %s %s", chatId, msgId))
	CWmDeleteMessageNotify(connId, chatId, msgId, BoolToInt(true))
}

func (handler *WmEventHandler) HandleLoggedOut() {
	LOG_INFO("logged out by server, reinit")
	connId := handler.connId

	LOG_TRACE(fmt.Sprintf("Call CWmReinit"))
	CWmReinit(connId)
}

func GetNameFromContactInfo(contactInfo types.ContactInfo) string {
	if len(contactInfo.FullName) > 0 {
		return SanitizeName(contactInfo.FullName)
	}

	if len(contactInfo.FirstName) > 0 {
		return SanitizeName(contactInfo.FirstName)
	}

	if len(contactInfo.PushName) > 0 {
		return SanitizeName(contactInfo.PushName)
	}

	if len(contactInfo.BusinessName) > 0 {
		return SanitizeName(contactInfo.BusinessName)
	}

	if len(contactInfo.RedactedPhone) > 0 {
		return SanitizeName(contactInfo.RedactedPhone)
	}

	return ""
}

func GetGroupDisplayName(connId int, groupInfo *types.GroupInfo) string {
	// Use group name if set
	if len(groupInfo.GroupName.Name) > 0 {
		return groupInfo.GroupName.Name
	}

	// Otherwise build group name from participants
	const maxParticipants = 6
	names := []string{}
	client := GetClient(connId)
	if client == nil {
		return "Unnamed Group"
	}
	for _, participant := range groupInfo.Participants {
		if len(names) >= maxParticipants {
			break
		}

		userId := StrFromJid(participant.JID)
		if IsSelfUser(client, userId) {
			continue
		}

		name := GetContactName(connId, userId)
		if len(name) == 0 {
			name = participant.DisplayName
		}

		names = append(names, name)
	}

	if len(names) == 0 {
		return "Unnamed Group"
	}

	if len(names) == 1 {
		return names[0]
	}

	if len(names) == 2 {
		return names[0] + " & " + names[1]
	}

	return strings.Join(names[:len(names)-1], ", ") + " & " + names[len(names)-1]
}

func PhoneFromUserId(userId string) string {
	phone := ""
	if strings.HasSuffix(userId, "@s.whatsapp.net") {
		phone = strings.Replace(userId, "@s.whatsapp.net", "", 1)
	}

	LOG_TRACE(fmt.Sprintf("user %s phone %s", userId, phone))
	return phone
}

func (handler *WmEventHandler) HandleSyncContacts() {
	LOG_TRACE(fmt.Sprintf("HandleSyncContacts"))
	GetContacts(handler.connId)
}

func AddNewsletterContact(connId int, newsletter *types.NewsletterMetadata, notify int) {
	newsletterId := StrFromJid(newsletter.ID)
	newsletterName := SanitizeName(newsletter.ThreadMeta.Name.Text)
	if len(newsletterName) == 0 {
		return
	}

	newsletterPhone := ""
	isSelf := BoolToInt(false)
	isAlias := BoolToInt(false)
	LOG_TRACE(fmt.Sprintf("Call CWmNewContactsNotify %s %s", newsletterId, newsletterName))
	CWmNewContactsNotify(connId, newsletterId, newsletterName, newsletterPhone, isSelf, isAlias, notify)
	AddContactName(connId, newsletterId, newsletterName)
}

func UpdateNewsletterMute(connId int, newsletter *types.NewsletterMetadata) {
	if newsletter.ViewerMeta == nil {
		return
	}

	newsletterId := StrFromJid(newsletter.ID)
	isMuted := (newsletter.ViewerMeta.Mute == types.NewsletterMuteOn)
	LOG_TRACE(fmt.Sprintf("Call CWmUpdateMuteNotify %s %s", newsletterId, strconv.FormatBool(isMuted)))
	CWmUpdateMuteNotify(connId, newsletterId, BoolToInt(isMuted))
}

func GetContacts(connId int) {
	LOG_TRACE(fmt.Sprintf("GetContacts"))
	CWmSetStatus(connId, FlagFetching)

	var client *whatsmeow.Client = GetClient(connId)
	if client == nil || client.Store.ID == nil {
		LOG_WARNING("client or Store.ID is nil")
		CWmClearStatus(connId, FlagFetching)
		return
	}

	// common
	var notify int = NotifyCache // defer notification until last contact

	// special handling for self (if not in contacts)
	{
		selfId := StrFromJid(*client.Store.ID)
		selfName := client.Store.PushName // used for mentions
		selfPhone := PhoneFromUserId(StrFromJid(*client.Store.ID))
		isSelf := BoolToInt(true) // self
		isAlias := BoolToInt(false)

		LOG_TRACE(fmt.Sprintf("Call CWmNewContactsNotify %s %s", selfId, selfName))
		CWmNewContactsNotify(connId, selfId, selfName, selfPhone, isSelf, isAlias, notify)
		AddContactName(connId, selfId, selfName)

		selfLid := StrFromJid(client.Store.LID)
		isAlias = BoolToInt(true)
		LOG_TRACE(fmt.Sprintf("Call CWmNewContactsNotify %s %s", selfLid, selfName))
		CWmNewContactsNotify(connId, selfLid, selfName, selfPhone, isSelf, isAlias, notify)
		AddContactName(connId, selfLid, selfName)
	}

	// contacts
	ctx := context.TODO()
	contacts, contErr := client.Store.Contacts.GetAllContacts(ctx)
	if contErr != nil {
		LOG_WARNING(fmt.Sprintf("get all contacts failed %#v", contErr))
	} else {
		LOG_TRACE(fmt.Sprintf("contacts %#v", contacts))
		var userIdPhones map[string]string = make(map[string]string)      // phone
		var userIdNames map[string]string = make(map[string]string)       // contacts
		var aliasUserIdNames map[string]string = make(map[string]string)  // public
		var senderUserIdNames map[string]string = make(map[string]string) // public/phone

		// add regular data first (address book names)
		for jid, contactInfo := range contacts {
			if jid.Server != types.HiddenUserServer {
				name := GetNameFromContactInfo(contactInfo)
				userId := StrFromJid(jid)
				if len(name) > 0 {
					userIdNames[userId] = name
					userIdPhones[userId] = PhoneFromUserId(userId)

					// add lid alias if available
					if lid, _ := client.Store.LIDs.GetLIDForPN(ctx, jid); !lid.IsEmpty() {
						userLid := StrFromJid(lid)
						aliasUserIdNames[userLid] = name
						userIdPhones[userLid] = userIdPhones[userId]
					}
				} else {
					// whatsmeow keeps contacts removed from the address book, with blank names
					LOG_DEBUG(fmt.Sprintf("Skip empty name %s", userId))
				}
			}
		}

		// add lid-based data second (public names)
		for jid, contactInfo := range contacts {
			if jid.Server == types.HiddenUserServer {
				name := GetNameFromContactInfo(contactInfo)
				userId := StrFromJid(jid)
				if len(name) > 0 {
					// check for phone-number based id
					if pid, _ := client.Store.LIDs.GetPNForLID(ctx, jid); !pid.IsEmpty() {
						// check that it's present in the regular userIdNames map
						userPid := StrFromJid(pid)
						if pname, ok := userIdNames[userPid]; ok {
							// if found, treat this jid as an alias, using phone-number based name
							aliasUserIdNames[userId] = pname
							userIdPhones[userId] = userIdPhones[userPid]
						} else {
							// if not found, use only phone number, keep name from lid
							userIdNames[userId] = name
							userIdPhones[userId] = PhoneFromUserId(userPid)
						}

						continue
					}

					// otherwise, treat it as non-alias, and use lid-based name
					userIdNames[userId] = name
					userIdPhones[userId] = ""
				} else {
					LOG_DEBUG(fmt.Sprintf("Skip empty name %s", userId))
				}
			}
		}

		// add alias names based on local cache
		senders := GetAllSenders(connId)
		for userId, name := range senders {
			if _, ok := userIdNames[userId]; ok {
				RemoveSender(connId, userId)
			} else if _, ok := aliasUserIdNames[userId]; ok {
				RemoveSender(connId, userId)
			} else {
				senderUserIdNames[userId] = name
				userIdPhones[userId] = ""
			}
		}

		// propagate regular names
		for userId, name := range userIdNames {
			isSelf := IsSelfUser(client, userId)
			if !isSelf {
				phone := userIdPhones[userId]
				isAlias := BoolToInt(false)
				LOG_TRACE(fmt.Sprintf("Call CWmNewContactsNotify regular %s %s", userId, name))
				CWmNewContactsNotify(connId, userId, name, phone, BoolToInt(isSelf), isAlias, notify)
				AddContactName(connId, userId, name)
			}
		}

		// propagate alias names
		for userId, name := range aliasUserIdNames {
			isSelf := IsSelfUser(client, userId)
			if !isSelf {
				phone := userIdPhones[userId]
				isAlias := BoolToInt(true)
				LOG_TRACE(fmt.Sprintf("Call CWmNewContactsNotify alias %s %s", userId, name))
				CWmNewContactsNotify(connId, userId, name, phone, BoolToInt(isSelf), isAlias, notify)
				AddContactName(connId, userId, name)
			}
		}

		// propagate sender names
		for userId, name := range senderUserIdNames {
			isSelf := IsSelfUser(client, userId)
			if !isSelf {
				phone := userIdPhones[userId]
				isAlias := BoolToInt(true)
				LOG_TRACE(fmt.Sprintf("Call CWmNewContactsNotify sender %s %s", userId, name))
				CWmNewContactsNotify(connId, userId, name, phone, BoolToInt(isSelf), isAlias, notify)
				AddContactName(connId, userId, name)
			}
		}

		// propagate names for chats not named above, ex: business accounts not in address book
		now := time.Now().Unix()
		var lookupJids []types.JID
		var fallbackIds []string
		for _, chatId := range GetKnownChats(connId) {
			jid, err := types.ParseJID(chatId)
			if (err != nil) || (jid.Server != types.DefaultUserServer) || (jid.User == "0") ||
				IsSelfUser(client, chatId) {
				continue
			}

			if _, ok := userIdNames[chatId]; ok {
				RemoveLookupRetryTime(connId, chatId)
				continue
			}

			if now < GetLookupRetryTime(connId, chatId) {
				fallbackIds = append(fallbackIds, chatId) // looked up recently, without verified name
			} else {
				lookupJids = append(lookupJids, jid)
			}
		}

		const lookupBatchSize = 100
		verifiedCount := 0
		for batchStart := 0; batchStart < len(lookupJids); batchStart += lookupBatchSize {
			batchEnd := min(batchStart+lookupBatchSize, len(lookupJids))
			batchJids := lookupJids[batchStart:batchEnd]

			// whatsmeow stores verified business names found, but does not return them
			_, infoErr := client.GetUserInfo(ctx, batchJids)
			if infoErr != nil {
				LOG_WARNING(fmt.Sprintf("get user info failed %#v", infoErr))
			}

			for _, jid := range batchJids {
				userId := StrFromJid(jid)
				name := ""
				if contactInfo, err := client.Store.Contacts.GetContact(ctx, jid); err == nil {
					name = SanitizeName(contactInfo.BusinessName)
				}

				if len(name) == 0 {
					if infoErr == nil {
						// retry in 23-37 days, spread to avoid many look ups at the same startup
						retryTime := now + (23 * 86400) + rand.Int63n(14*86400)
						SetLookupRetryTime(connId, userId, retryTime)
					}

					fallbackIds = append(fallbackIds, userId)
					continue
				}

				verifiedCount++
				phone := PhoneFromUserId(userId)
				isAlias := BoolToInt(false)
				LOG_TRACE(fmt.Sprintf("Call CWmNewContactsNotify verified %s %s", userId, name))
				CWmNewContactsNotify(connId, userId, name, phone, BoolToInt(false), isAlias, notify)
				AddContactName(connId, userId, name)
			}
		}

		if len(lookupJids) > 0 {
			LOG_INFO(fmt.Sprintf("looked up names for %d chats, %d verified", len(lookupJids), verifiedCount))
		}

		// fall back to phone number, as alias to exclude it from contact list
		for _, userId := range fallbackIds {
			phone := PhoneFromUserId(userId)
			name := "+" + phone
			isAlias := BoolToInt(true)
			LOG_TRACE(fmt.Sprintf("Call CWmNewContactsNotify fallback %s %s", userId, name))
			CWmNewContactsNotify(connId, userId, name, phone, BoolToInt(false), isAlias, notify)
			AddContactName(connId, userId, name)
		}
	}

	// groups
	groups, groupErr := client.GetJoinedGroups(ctx)
	if groupErr != nil {
		LOG_WARNING(fmt.Sprintf("get joined groups failed %#v", groupErr))
	} else {
		LOG_TRACE(fmt.Sprintf("groups %#v", groups))
		for _, group := range groups {
			if group == nil {
				continue
			}

			groupId := StrFromJid(group.JID)
			groupName := GetGroupDisplayName(connId, group)
			groupPhone := ""
			isSelf := BoolToInt(false)
			isAlias := BoolToInt(false)
			LOG_TRACE(fmt.Sprintf("Call CWmNewContactsNotify %s %s", groupId, groupName))
			CWmNewContactsNotify(connId, groupId, groupName, groupPhone, isSelf, isAlias, notify)
			AddContactName(connId, groupId, groupName)

			SetExpiration(connId, groupId, group.GroupEphemeral.DisappearingTimer)
		}
	}

	// channels
	newsletters, newsletterErr := client.GetSubscribedNewsletters(ctx)
	if newsletterErr != nil {
		LOG_WARNING(fmt.Sprintf("get subscribed newsletters failed %#v", newsletterErr))
	} else {
		for _, newsletter := range newsletters {
			if newsletter == nil {
				continue
			}

			AddNewsletterContact(connId, newsletter, notify)
			UpdateNewsletterMute(connId, newsletter)
		}
	}

	// special handling for official whatsapp account
	{
		whatsappId := "0@s.whatsapp.net"
		whatsappName := "WhatsApp"
		whatsappPhone := ""
		isSelf := BoolToInt(false)
		isAlias := BoolToInt(false)
		LOG_TRACE(fmt.Sprintf("Call CWmNewContactsNotify %s %s", whatsappId, whatsappName))
		CWmNewContactsNotify(connId, whatsappId, whatsappName, whatsappPhone, isSelf, isAlias, notify)
		AddContactName(connId, whatsappId, whatsappName)
	}

	// special handling for status updates
	{
		statusId := "status@broadcast"
		statusName := "Status Updates"
		statusPhone := ""
		isSelf := BoolToInt(false)
		isAlias := BoolToInt(false)
		notify = NotifySendCached // perform notification upon last contact
		LOG_TRACE(fmt.Sprintf("Call CWmNewContactsNotify %s %s", statusId, statusName))
		CWmNewContactsNotify(connId, statusId, statusName, statusPhone, isSelf, isAlias, notify)
		AddContactName(connId, statusId, statusName)
	}

	SetNamesSynced(connId, true)
	CWmClearStatus(connId, FlagFetching)
}

// ContactCard holds the contact details displayed for a shared contact.
type ContactCard struct {
	Name   string
	Phones []string
	Emails []string
}

// FormatContactCards formats one or more contact cards as a "[Contact]" tag on its own line,
// followed by "Field: value" lines per contact, with contacts separated by a blank line.
func FormatContactCards(cards []ContactCard) string {
	var blocks []string
	for _, card := range cards {
		var lines []string
		if card.Name != "" {
			lines = append(lines, "Name: "+card.Name)
		}
		if len(card.Phones) > 0 {
			lines = append(lines, "Phone: "+strings.Join(card.Phones, ", "))
		}
		if len(card.Emails) > 0 {
			lines = append(lines, "Email: "+strings.Join(card.Emails, ", "))
		}

		if len(lines) > 0 {
			blocks = append(blocks, strings.Join(lines, "\n"))
		}
	}

	if len(blocks) == 0 {
		return "[Contact]"
	}

	return "[Contact]\n" + strings.Join(blocks, "\n\n")
}

// GetVcardValues gets the values of a vCard field (ex: "TEL", "EMAIL"), ignoring any item group
// prefix and type params, i.e. "item1.EMAIL;type=INTERNET:a@b.c" is field "EMAIL" with value "a@b.c".
func GetVcardValues(vcard string, field string) []string {
	var values []string
	for _, line := range strings.Split(vcard, "\n") {
		colonPos := strings.Index(line, ":")
		if colonPos == -1 {
			continue
		}

		name := line[:colonPos]
		if semiPos := strings.Index(name, ";"); semiPos != -1 {
			name = name[:semiPos]
		}
		if dotPos := strings.Index(name, "."); dotPos != -1 {
			name = name[dotPos+1:]
		}

		if !strings.EqualFold(strings.TrimSpace(name), field) {
			continue
		}

		if value := strings.TrimSpace(line[colonPos+1:]); value != "" {
			values = append(values, value)
		}
	}

	return values
}

func GetContactCards(contacts []*waE2E.ContactMessage) []ContactCard {
	var cards []ContactCard
	for _, contact := range contacts {
		vcard := contact.GetVcard()
		cards = append(cards, ContactCard{
			Name:   strings.TrimSpace(contact.GetDisplayName()),
			Phones: GetVcardValues(vcard, "TEL"),
			Emails: GetVcardValues(vcard, "EMAIL"),
		})
	}

	return cards
}

func (handler *WmEventHandler) HandleMessage(messageInfo types.MessageInfo, msg *waE2E.Message, isSyncRead bool, sortOffset int) {
	switch {
	case msg.Conversation != nil || msg.ExtendedTextMessage != nil:
		handler.HandleTextMessage(messageInfo, msg, isSyncRead, sortOffset)

	case msg.ImageMessage != nil:
		handler.HandleImageMessage(messageInfo, msg, isSyncRead, sortOffset)

	case msg.VideoMessage != nil || msg.PtvMessage != nil:
		handler.HandleVideoMessage(messageInfo, msg, isSyncRead, sortOffset)

	case msg.AudioMessage != nil:
		handler.HandleAudioMessage(messageInfo, msg, isSyncRead, sortOffset)

	case msg.DocumentMessage != nil:
		handler.HandleDocumentMessage(messageInfo, msg, isSyncRead, sortOffset)

	case msg.StickerMessage != nil:
		handler.HandleStickerMessage(messageInfo, msg, isSyncRead, sortOffset)

	case msg.TemplateMessage != nil:
		handler.HandleTemplateMessage(messageInfo, msg, isSyncRead, sortOffset)

	case msg.ReactionMessage != nil:
		// reactions carry no timeSent, so they need no sort offset
		handler.HandleReactionMessage(messageInfo, msg, isSyncRead)

	case msg.ProtocolMessage != nil:
		handler.HandleProtocolMessage(messageInfo, msg, isSyncRead, sortOffset)

	case msg.PinInChatMessage != nil:
		handler.HandlePinInChatMessage(messageInfo, msg)

	case msg.ContactMessage != nil, msg.ContactsArrayMessage != nil:
		contacts := msg.ContactsArrayMessage.GetContacts()
		if msg.ContactMessage != nil {
			contacts = []*waE2E.ContactMessage{msg.ContactMessage}
		}

		contactText := FormatContactCards(GetContactCards(contacts))
		msg.Conversation = &contactText
		handler.HandleTextMessage(messageInfo, msg, isSyncRead, sortOffset)

	case msg.SecretEncryptedMessage != nil:
		handler.HandleSecretEncryptedMessage(messageInfo, msg, isSyncRead, sortOffset)

	default:
		handler.HandleUnsupportedMessage(messageInfo, msg, isSyncRead, sortOffset)
	}

	// after the message is handled, so a failure here cannot lose it
	if expiration, found := GetMessageExpiration(msg); found {
		if client := GetClient(handler.connId); client != nil {
			SetExpiration(handler.connId, GetChatId(client, &messageInfo.Chat, &messageInfo.Sender), expiration)
		}
	}
}

func (handler *WmEventHandler) HandlePinInChatMessage(messageInfo types.MessageInfo, msg *waE2E.Message) {
	LOG_TRACE(fmt.Sprintf("PinInChatMessage"))

	connId := handler.connId
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}

	pin := msg.GetPinInChatMessage()
	if pin == nil {
		LOG_WARNING("get pin in chat message failed")
		return
	}

	chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
	msgId := pin.GetKey().GetID()
	isPinned := (pin.GetType() == waE2E.PinInChatMessage_PIN_FOR_ALL)

	LOG_TRACE(fmt.Sprintf("Call CWmNewMessageIsPinnedNotify %s %s %t", chatId, msgId, isPinned))
	CWmNewMessageIsPinnedNotify(connId, chatId, msgId, BoolToInt(isPinned))
}

func (handler *WmEventHandler) ProcessContextInfo(contextInfo *waE2E.ContextInfo, quotedId *string, text *string) {
	if contextInfo != nil {
		if quotedId != nil {
			*quotedId = contextInfo.GetStanzaID()
		}

		if (contextInfo.MentionedJID != nil) && (text != nil) {
			connId := handler.connId
			for _, mentionedStr := range contextInfo.MentionedJID {
				mentionedStrParts := strings.SplitN(mentionedStr, "@", 2)
				mentionedJid, _ := types.ParseJID(mentionedStr)      // ex: 121874109111111@lid
				mentionedId := StrFromJid(mentionedJid)              // ex: 121874109111111@lid (skip phone mapping, whatsapp mentions only in groups)
				mentionedName := GetContactName(connId, mentionedId) // ex: Michael Scott
				mentionedOrigText := "@" + mentionedStrParts[0]      // ex: @121874109111111
				mentionedQuoted := CWmAppConfigGetNum("mentions_quoted") != 0
				mentionedHasSpace := strings.Contains(mentionedName, " ")
				var mentionedNewText string
				if mentionedQuoted && mentionedHasSpace {
					mentionedNewText = "@[" + mentionedName + "]" // ex: @[Michael Scott]
				} else {
					mentionedNewText = "@" + mentionedName // ex: @Michael Scott
				}
				LOG_TRACE(fmt.Sprintf("mention jid %s id %s name %s", StrFromJid(mentionedJid), mentionedId, mentionedName)) // @todo: remove
				*text = strings.ReplaceAll(*text, mentionedOrigText, mentionedNewText)
			}
		}
	}
}

func (handler *WmEventHandler) ProcessMessageInfo(messageInfo types.MessageInfo) {
	connId := handler.connId
	var client *whatsmeow.Client = GetClient(connId)
	if client == nil {
		return
	}
	userId := GetUserId(client, &messageInfo.Chat, &messageInfo.Sender)
	if messageInfo.Sender.Server != types.HiddenUserServer {
		return
	}

	if HasContact(connId, userId) || HasSender(connId, userId) {
		return
	}

	// check for phone-number based id
	ctx := context.TODO()
	if pid, _ := client.Store.LIDs.GetPNForLID(ctx, messageInfo.Sender); !pid.IsEmpty() {
		userPid := StrFromJid(pid)
		name := PhoneFromUserId(userPid)
		LOG_TRACE(fmt.Sprintf("add sender %s %s", userId, name))
		AddSender(connId, userId, name)

		if GetNamesSynced(connId) {
			phone := ""
			isSelf := BoolToInt(false)
			isAlias := BoolToInt(true)
			var notify int = NotifyDirect // notify without cache
			LOG_TRACE(fmt.Sprintf("Call CWmNewContactsNotify sender %s %s", userId, name))
			CWmNewContactsNotify(connId, userId, name, phone, isSelf, isAlias, notify)
			AddContactName(connId, userId, name)
		}
	}
}

func (handler *WmEventHandler) HandleTextMessage(messageInfo types.MessageInfo, msg *waE2E.Message, isSyncRead bool, sortOffset int) {
	LOG_TRACE(fmt.Sprintf("TextMessage"))

	connId := handler.connId
	var client *whatsmeow.Client = GetClient(handler.connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}
	text := ""

	// text
	quotedId := ""
	if msg.GetExtendedTextMessage() == nil {
		text = msg.GetConversation()
	} else {
		text = msg.GetExtendedTextMessage().GetText()
		ci := msg.GetExtendedTextMessage().GetContextInfo()
		handler.ProcessContextInfo(ci, &quotedId, &text)
	}

	// file id, path and status
	fileId := ""
	filePath := ""
	fileStatus := FileStatusNone

	// general
	chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
	msgId := messageInfo.ID
	fromMe := messageInfo.IsFromMe
	senderId := GetUserId(client, &messageInfo.Chat, &messageInfo.Sender)
	isSelfChat := IsSelfChat(client, chatId)
	timeSent := int(messageInfo.Timestamp.Unix())
	isRead := IsRead(isSyncRead, isSelfChat, fromMe, messageInfo.Timestamp, GetTimeRead(connId, chatId))
	isEdited := (messageInfo.Edit == "1")

	ResetTypingStatus(connId, chatId, senderId, fromMe, isSyncRead)
	handler.ProcessMessageInfo(messageInfo)

	LOG_TRACE(fmt.Sprintf("Call CWmNewMessagesNotify %s: %s", chatId, text))
	CWmNewMessagesNotify(connId, chatId, msgId, senderId, text, BoolToInt(fromMe), quotedId, fileId, filePath, fileStatus, timeSent,
		BoolToInt(isRead), BoolToInt(isEdited), sortOffset)
}

func (handler *WmEventHandler) HandleImageMessage(messageInfo types.MessageInfo, msg *waE2E.Message, isSyncRead bool, sortOffset int) {
	LOG_TRACE(fmt.Sprintf("ImageMessage"))

	connId := handler.connId
	var client *whatsmeow.Client = GetClient(handler.connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}

	// get image part
	img := msg.GetImageMessage()
	if img == nil {
		LOG_WARNING(fmt.Sprintf("get image message failed"))
		return
	}

	// get extension
	ext := ExtensionByType(img.GetMimetype(), ".jpg")

	// text
	text := img.GetCaption()
	isEdited := (messageInfo.Edit == "1")

	// context
	quotedId := ""
	ci := img.GetContextInfo()
	handler.ProcessContextInfo(ci, &quotedId, &text)

	// file path, id and status
	filePath := ""
	fileId := ""
	fileStatus := FileStatusNotDownloaded
	if !isEdited {
		var tmpPath string = GetPath(connId) + "/tmp"
		filePath = fmt.Sprintf("%s/%s%s", tmpPath, messageInfo.ID, ext)
		fileId = DownloadableMessageToFileId(client, img, filePath)
	}

	// general
	chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
	msgId := messageInfo.ID
	fromMe := messageInfo.IsFromMe
	senderId := GetUserId(client, &messageInfo.Chat, &messageInfo.Sender)
	isSelfChat := IsSelfChat(client, chatId)
	timeSent := int(messageInfo.Timestamp.Unix())
	isRead := IsRead(isSyncRead, isSelfChat, fromMe, messageInfo.Timestamp, GetTimeRead(connId, chatId))

	ResetTypingStatus(connId, chatId, senderId, fromMe, isSyncRead)
	handler.ProcessMessageInfo(messageInfo)

	LOG_TRACE(fmt.Sprintf("Call CWmNewMessagesNotify %s: image", chatId))
	CWmNewMessagesNotify(connId, chatId, msgId, senderId, text, BoolToInt(fromMe), quotedId, fileId, filePath, fileStatus, timeSent,
		BoolToInt(isRead), BoolToInt(isEdited), sortOffset)
}

func (handler *WmEventHandler) HandleVideoMessage(messageInfo types.MessageInfo, msg *waE2E.Message, isSyncRead bool, sortOffset int) {
	LOG_TRACE(fmt.Sprintf("VideoMessage"))

	connId := handler.connId
	var client *whatsmeow.Client = GetClient(handler.connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}

	// get video part
	vid := msg.GetVideoMessage()
	if vid == nil {
		// video note / ptv
		vid = msg.GetPtvMessage()
	}
	if vid == nil {
		LOG_WARNING(fmt.Sprintf("get video message failed"))
		return
	}

	// get extension
	ext := ExtensionByType(vid.GetMimetype(), ".mp4")

	// text
	text := vid.GetCaption()
	isEdited := (messageInfo.Edit == "1")

	// context
	quotedId := ""
	ci := vid.GetContextInfo()
	handler.ProcessContextInfo(ci, &quotedId, &text)

	// file path, id and status
	filePath := ""
	fileId := ""
	fileStatus := FileStatusNotDownloaded
	if !isEdited {
		var tmpPath string = GetPath(connId) + "/tmp"
		filePath = fmt.Sprintf("%s/%s%s", tmpPath, messageInfo.ID, ext)
		fileId = DownloadableMessageToFileId(client, vid, filePath)
	}

	// general
	chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
	msgId := messageInfo.ID
	fromMe := messageInfo.IsFromMe
	senderId := GetUserId(client, &messageInfo.Chat, &messageInfo.Sender)
	isSelfChat := IsSelfChat(client, chatId)
	timeSent := int(messageInfo.Timestamp.Unix())
	isRead := IsRead(isSyncRead, isSelfChat, fromMe, messageInfo.Timestamp, GetTimeRead(connId, chatId))

	ResetTypingStatus(connId, chatId, senderId, fromMe, isSyncRead)
	handler.ProcessMessageInfo(messageInfo)

	LOG_TRACE(fmt.Sprintf("Call CWmNewMessagesNotify %s: video", chatId))
	CWmNewMessagesNotify(connId, chatId, msgId, senderId, text, BoolToInt(fromMe), quotedId, fileId, filePath, fileStatus, timeSent,
		BoolToInt(isRead), BoolToInt(isEdited), sortOffset)
}

func (handler *WmEventHandler) HandleAudioMessage(messageInfo types.MessageInfo, msg *waE2E.Message, isSyncRead bool, sortOffset int) {
	LOG_TRACE(fmt.Sprintf("AudioMessage"))

	connId := handler.connId
	var client *whatsmeow.Client = GetClient(handler.connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}

	// get audio part
	aud := msg.GetAudioMessage()
	if aud == nil {
		LOG_WARNING(fmt.Sprintf("get audio message failed"))
		return
	}

	// get extension
	ext := ExtensionByType(aud.GetMimetype(), ".ogg")

	// text
	text := ""

	// context
	quotedId := ""
	ci := aud.GetContextInfo()
	handler.ProcessContextInfo(ci, &quotedId, &text)

	// file id, path and status
	var tmpPath string = GetPath(connId) + "/tmp"
	filePath := fmt.Sprintf("%s/%s%s", tmpPath, messageInfo.ID, ext)
	fileId := DownloadableMessageToFileId(client, aud, filePath)
	fileStatus := FileStatusNotDownloaded

	// general
	chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
	msgId := messageInfo.ID
	fromMe := messageInfo.IsFromMe
	senderId := GetUserId(client, &messageInfo.Chat, &messageInfo.Sender)
	isSelfChat := IsSelfChat(client, chatId)
	timeSent := int(messageInfo.Timestamp.Unix())
	isRead := IsRead(isSyncRead, isSelfChat, fromMe, messageInfo.Timestamp, GetTimeRead(connId, chatId))
	isEdited := (messageInfo.Edit == "1")

	ResetTypingStatus(connId, chatId, senderId, fromMe, isSyncRead)
	handler.ProcessMessageInfo(messageInfo)

	LOG_TRACE(fmt.Sprintf("Call CWmNewMessagesNotify %s: audio", chatId))
	CWmNewMessagesNotify(connId, chatId, msgId, senderId, text, BoolToInt(fromMe), quotedId, fileId, filePath, fileStatus, timeSent,
		BoolToInt(isRead), BoolToInt(isEdited), sortOffset)
}

func (handler *WmEventHandler) HandleDocumentMessage(messageInfo types.MessageInfo, msg *waE2E.Message, isSyncRead bool, sortOffset int) {
	LOG_TRACE(fmt.Sprintf("DocumentMessage"))

	connId := handler.connId
	var client *whatsmeow.Client = GetClient(handler.connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}

	// get doc part
	doc := msg.GetDocumentMessage()
	if doc == nil {
		LOG_WARNING(fmt.Sprintf("get document message failed"))
		return
	}

	// text
	text := doc.GetCaption()
	isEdited := (messageInfo.Edit == "1")

	// context
	quotedId := ""
	ci := doc.GetContextInfo()
	handler.ProcessContextInfo(ci, &quotedId, &text)

	// file path, id and status
	filePath := ""
	fileId := ""
	fileStatus := FileStatusNotDownloaded
	if !isEdited {
		var tmpPath string = GetPath(connId) + "/tmp"
		filePath = fmt.Sprintf("%s/%s-%s", tmpPath, messageInfo.ID, doc.GetFileName())
		fileId = DownloadableMessageToFileId(client, doc, filePath)
	}

	// general
	chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
	msgId := messageInfo.ID
	fromMe := messageInfo.IsFromMe
	senderId := GetUserId(client, &messageInfo.Chat, &messageInfo.Sender)
	isSelfChat := IsSelfChat(client, chatId)
	timeSent := int(messageInfo.Timestamp.Unix())
	isRead := IsRead(isSyncRead, isSelfChat, fromMe, messageInfo.Timestamp, GetTimeRead(connId, chatId))

	ResetTypingStatus(connId, chatId, senderId, fromMe, isSyncRead)
	handler.ProcessMessageInfo(messageInfo)

	LOG_TRACE(fmt.Sprintf("Call CWmNewMessagesNotify %s: document", chatId))
	CWmNewMessagesNotify(connId, chatId, msgId, senderId, text, BoolToInt(fromMe), quotedId, fileId, filePath, fileStatus, timeSent,
		BoolToInt(isRead), BoolToInt(isEdited), sortOffset)
}

func (handler *WmEventHandler) HandleStickerMessage(messageInfo types.MessageInfo, msg *waE2E.Message, isSyncRead bool, sortOffset int) {
	LOG_TRACE(fmt.Sprintf("StickerMessage"))

	connId := handler.connId
	var client *whatsmeow.Client = GetClient(handler.connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}

	// get sticker part
	sticker := msg.GetStickerMessage()
	if sticker == nil {
		LOG_WARNING(fmt.Sprintf("get sticker message failed"))
		return
	}

	// get extension
	ext := ExtensionByType(sticker.GetMimetype(), ".webp")

	// text
	text := ""

	// context
	quotedId := ""
	ci := sticker.GetContextInfo()
	handler.ProcessContextInfo(ci, &quotedId, &text)

	// file id, path and status
	var tmpPath string = GetPath(connId) + "/tmp"
	filePath := fmt.Sprintf("%s/%s%s", tmpPath, messageInfo.ID, ext)
	fileId := DownloadableMessageToFileId(client, sticker, filePath)
	fileStatus := FileStatusNotDownloaded

	// general
	chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
	msgId := messageInfo.ID
	fromMe := messageInfo.IsFromMe
	senderId := GetUserId(client, &messageInfo.Chat, &messageInfo.Sender)
	isSelfChat := IsSelfChat(client, chatId)
	timeSent := int(messageInfo.Timestamp.Unix())
	isRead := IsRead(isSyncRead, isSelfChat, fromMe, messageInfo.Timestamp, GetTimeRead(connId, chatId))
	isEdited := (messageInfo.Edit == "1")

	ResetTypingStatus(connId, chatId, senderId, fromMe, isSyncRead)
	handler.ProcessMessageInfo(messageInfo)

	LOG_TRACE(fmt.Sprintf("Call CWmNewMessagesNotify %s: sticker", chatId))
	CWmNewMessagesNotify(connId, chatId, msgId, senderId, text, BoolToInt(fromMe), quotedId, fileId, filePath, fileStatus, timeSent,
		BoolToInt(isRead), BoolToInt(isEdited), sortOffset)
}

func (handler *WmEventHandler) HandleTemplateMessage(messageInfo types.MessageInfo, msg *waE2E.Message, isSyncRead bool, sortOffset int) {
	LOG_TRACE(fmt.Sprintf("TemplateMessage"))

	connId := handler.connId
	var client *whatsmeow.Client = GetClient(handler.connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}

	// get template part
	tpl := msg.GetTemplateMessage()
	if tpl == nil {
		LOG_WARNING(fmt.Sprintf("get template message failed"))
		return
	}

	// handle hydrated template
	hydtpl := tpl.GetHydratedTemplate()
	if hydtpl == nil {
		LOG_TRACE(fmt.Sprintf("unhandled template type"))
		return
	}

	// text slice
	var texts []string

	// title
	switch hydtitle := hydtpl.GetTitle().(type) {
	case *waE2E.TemplateMessage_HydratedFourRowTemplate_DocumentMessage:
		texts = append(texts, "[Document]")
	case *waE2E.TemplateMessage_HydratedFourRowTemplate_ImageMessage:
		texts = append(texts, "[Image]")
	case *waE2E.TemplateMessage_HydratedFourRowTemplate_VideoMessage:
		texts = append(texts, "[Video]")
	case *waE2E.TemplateMessage_HydratedFourRowTemplate_LocationMessage:
		texts = append(texts, "[Location]")
	case *waE2E.TemplateMessage_HydratedFourRowTemplate_HydratedTitleText:
		if hydtitle.HydratedTitleText != "" {
			texts = append(texts, hydtitle.HydratedTitleText)
		}
	}

	// content
	content := hydtpl.GetHydratedContentText()
	if content != "" {
		texts = append(texts, content)
	}

	// buttons
	buttons := hydtpl.GetHydratedButtons()
	for _, button := range buttons {
		switch hydbutton := button.GetHydratedButton().(type) {
		case *waE2E.HydratedTemplateButton_QuickReplyButton:
			texts = append(texts, fmt.Sprintf("%s", hydbutton.QuickReplyButton.GetDisplayText()))
		case *waE2E.HydratedTemplateButton_CallButton:
			texts = append(texts, fmt.Sprintf("%s: %s", hydbutton.CallButton.GetDisplayText(), hydbutton.CallButton.GetPhoneNumber()))
		}
	}

	// footer
	footer := hydtpl.GetHydratedFooterText()
	if footer != "" {
		texts = append(texts, footer)
	}

	// text
	text := strings.Join(texts, "\n")

	// context
	quotedId := ""
	ci := tpl.GetContextInfo()
	handler.ProcessContextInfo(ci, &quotedId, &text)

	// file id, path and status
	fileId := ""
	filePath := ""
	fileStatus := FileStatusNone

	// general
	chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
	msgId := messageInfo.ID
	fromMe := messageInfo.IsFromMe
	senderId := GetUserId(client, &messageInfo.Chat, &messageInfo.Sender)
	isSelfChat := IsSelfChat(client, chatId)
	timeSent := int(messageInfo.Timestamp.Unix())
	isRead := IsRead(isSyncRead, isSelfChat, fromMe, messageInfo.Timestamp, GetTimeRead(connId, chatId))
	isEdited := (messageInfo.Edit == "1")

	ResetTypingStatus(connId, chatId, senderId, fromMe, isSyncRead)
	handler.ProcessMessageInfo(messageInfo)

	LOG_TRACE(fmt.Sprintf("Call CWmNewMessagesNotify %s: template", chatId))
	CWmNewMessagesNotify(connId, chatId, msgId, senderId, text, BoolToInt(fromMe), quotedId, fileId, filePath, fileStatus, timeSent,
		BoolToInt(isRead), BoolToInt(isEdited), sortOffset)
}

func (handler *WmEventHandler) HandleReactionMessage(messageInfo types.MessageInfo, msg *waE2E.Message, isSyncRead bool) {
	LOG_TRACE(fmt.Sprintf("ReactionMessage"))

	connId := handler.connId
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}

	// get reaction part
	reaction := msg.GetReactionMessage()
	if reaction == nil {
		LOG_WARNING(fmt.Sprintf("get reaction message failed"))
		return
	}

	// general
	chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
	fromMe := messageInfo.IsFromMe
	senderId := GetUserId(client, &messageInfo.Chat, &messageInfo.Sender)
	text := reaction.GetText()
	msgId := reaction.GetKey().GetID()

	CWmNewMessageReactionNotify(connId, chatId, msgId, senderId, text, BoolToInt(fromMe))

	// @todo: add auto-marking reactions of read, investigate why below does not work
	//reMsgId := messageInfo.ID
	//WmMarkMessageRead(connId, chatId, senderId, reMsgId)
}

func (handler *WmEventHandler) HandleProtocolMessage(messageInfo types.MessageInfo, msg *waE2E.Message, isSyncRead bool, sortOffset int) {
	LOG_TRACE(fmt.Sprintf("ProtocolMessage"))

	// get protocol part
	protocol := msg.GetProtocolMessage()
	if protocol == nil {
		LOG_WARNING(fmt.Sprintf("get protocol message failed"))
		return
	}

	if protocol.GetType() == waE2E.ProtocolMessage_MESSAGE_EDIT {
		// handle message edit
		editedMsg := protocol.GetEditedMessage()
		if editedMsg != nil {
			newMessageInfo := messageInfo
			newMessageInfo.ID = protocol.GetKey().GetID()
			handler.HandleMessage(newMessageInfo, editedMsg, isSyncRead, sortOffset)
		} else {
			LOG_WARNING(fmt.Sprintf("get edited message failed"))
		}
	} else if protocol.GetType() == waE2E.ProtocolMessage_EPHEMERAL_SETTING {
		// handle disappearing messages timer change
		connId := handler.connId
		var client *whatsmeow.Client = GetClient(connId)
		if client == nil {
			LOG_WARNING("client is nil")
			return
		}
		chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
		SetExpiration(connId, chatId, protocol.GetEphemeralExpiration())
	} else if protocol.GetType() == waE2E.ProtocolMessage_REVOKE {
		// handle message revoke
		connId := handler.connId
		var client *whatsmeow.Client = GetClient(connId)
		if client == nil {
			LOG_WARNING("client is nil")
			return
		}
		chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
		msgId := protocol.GetKey().GetID()
		LOG_TRACE(fmt.Sprintf("Call CWmDeleteMessageNotify %s %s", chatId, msgId))
		CWmDeleteMessageNotify(connId, chatId, msgId, BoolToInt(messageInfo.IsFromMe))
	} else {
		LOG_TRACE(fmt.Sprintf("ProtocolMessage %#v ignore", protocol.GetType()))
	}
}

func (handler *WmEventHandler) HandleSecretEncryptedMessage(messageInfo types.MessageInfo, msg *waE2E.Message, isSyncRead bool, sortOffset int) {
	LOG_TRACE(fmt.Sprintf("SecretEncryptedMessage"))

	connId := handler.connId
	var client *whatsmeow.Client = GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}

	decrypted, err := client.DecryptSecretEncryptedMessage(context.TODO(), &events.Message{Info: messageInfo, Message: msg})
	if err != nil {
		LOG_WARNING(fmt.Sprintf("decrypt secret encrypted message failed: %v", err))
		return
	}

	originalId := msg.GetSecretEncryptedMessage().GetTargetMessageKey().GetID()
	if originalId != "" {
		newMessageInfo := messageInfo
		newMessageInfo.ID = originalId
		handler.HandleMessage(newMessageInfo, decrypted, isSyncRead, sortOffset)
	} else {
		handler.HandleMessage(messageInfo, decrypted, isSyncRead, sortOffset)
	}
}

func (handler *WmEventHandler) HandleUnsupportedMessage(messageInfo types.MessageInfo, msg *waE2E.Message, isSyncRead bool, sortOffset int) {
	// list from type Message struct in def.pb.go
	msgType := "Unknown"
	msgNotify := false
	switch {
	case msg.ImageMessage != nil:
		msgType = "ImageMessage"

	case msg.ExtendedTextMessage != nil:
		msgType = "ExtendedTextMessage"

	case msg.DocumentMessage != nil:
		msgType = "DocumentMessage"

	case msg.AudioMessage != nil:
		msgType = "AudioMessage"

	case msg.VideoMessage != nil:
		msgType = "VideoMessage"

	case msg.StickerMessage != nil:
		msgType = "StickerMessage"

	case msg.SenderKeyDistributionMessage != nil:
		msgType = "SenderKeyDistributionMessage"

	case msg.ContactMessage != nil:
		msgType = "Contact"
		msgNotify = true

	case msg.LocationMessage != nil:
		msgType = "Location"
		msgNotify = true

	case msg.Call != nil:
		msgType = "Call"
		msgNotify = true

	case msg.Chat != nil:
		msgType = "Chat"

	case msg.ContactsArrayMessage != nil:
		msgType = "ContactsArrayMessage"

	case msg.HighlyStructuredMessage != nil:
		msgType = "HighlyStructuredMessage"

	case msg.FastRatchetKeySenderKeyDistributionMessage != nil:
		msgType = "FastRatchetKeySenderKeyDistributionMessage"

	case msg.SendPaymentMessage != nil:
		msgType = "SendPaymentMessage"

	case msg.LiveLocationMessage != nil:
		msgType = "LiveLocation"
		msgNotify = true

	case msg.RequestPaymentMessage != nil:
		msgType = "RequestPaymentMessage"

	case msg.DeclinePaymentRequestMessage != nil:
		msgType = "DeclinePaymentRequestMessage"

	case msg.CancelPaymentRequestMessage != nil:
		msgType = "CancelPaymentRequestMessage"

	case msg.GroupInviteMessage != nil:
		msgType = "GroupInviteMessage"

	case msg.TemplateButtonReplyMessage != nil:
		msgType = "TemplateButtonReplyMessage"

	case msg.ProductMessage != nil:
		msgType = "ProductMessage"

	case msg.DeviceSentMessage != nil:
		msgType = "DeviceSentMessage"

	case msg.MessageContextInfo != nil:
		msgType = "MessageContextInfo"

	case msg.ListMessage != nil:
		msgType = "ListMessage"

	case msg.ViewOnceMessage != nil:
		msgType = "ViewOnceMessage"

	case msg.OrderMessage != nil:
		msgType = "OrderMessage"

	case msg.ListResponseMessage != nil:
		msgType = "ListResponseMessage"

	case msg.EphemeralMessage != nil:
		msgType = "EphemeralMessage"

	case msg.InvoiceMessage != nil:
		msgType = "InvoiceMessage"

	case msg.ButtonsMessage != nil:
		msgType = "ButtonsMessage"

	case msg.ButtonsResponseMessage != nil:
		msgType = "ButtonsResponseMessage"

	case msg.PaymentInviteMessage != nil:
		msgType = "PaymentInviteMessage"

	case msg.InteractiveMessage != nil:
		msgType = "InteractiveMessage"

	case msg.ReactionMessage != nil:
		msgType = "ReactionMessage"

	case msg.StickerSyncRmrMessage != nil:
		msgType = "StickerSyncRmrMessage"

	case msg.InteractiveResponseMessage != nil:
		msgType = "InteractiveResponseMessage"

	case msg.PollCreationMessage != nil:
		msgType = "PollCreationMessage"

	case msg.PollUpdateMessage != nil:
		msgType = "PollUpdateMessage"

	case msg.KeepInChatMessage != nil:
		msgType = "KeepInChatMessage"

	case msg.DocumentWithCaptionMessage != nil:
		msgType = "DocumentWithCaptionMessage"

	case msg.RequestPhoneNumberMessage != nil:
		msgType = "RequestPhoneNumberMessage"

	case msg.ViewOnceMessageV2 != nil:
		msgType = "ViewOnceMessageV2"

	case msg.EncReactionMessage != nil:
		msgType = "EncReactionMessage"

	case msg.EditedMessage != nil:
		msgType = "EditedMessage"

	case msg.ViewOnceMessageV2Extension != nil:
		msgType = "ViewOnceMessageV2Extension"

	case msg.PollCreationMessageV2 != nil:
		msgType = "PollCreationMessageV2"

	case msg.ScheduledCallCreationMessage != nil:
		msgType = "ScheduledCallCreationMessage"

	case msg.GroupMentionedMessage != nil:
		msgType = "GroupMentionedMessage"

	case msg.PollCreationMessageV3 != nil:
		msgType = "PollCreationMessageV3"

	case msg.ScheduledCallEditMessage != nil:
		msgType = "ScheduledCallEditMessage"

	case msg.PtvMessage != nil:
		msgType = "PtvMessage"
	}

	if !msgNotify {
		LOG_TRACE(fmt.Sprintf("%s ignore", msgType))
		return
	} else {
		LOG_TRACE(fmt.Sprintf("%s notify", msgType))
	}

	connId := handler.connId
	var client *whatsmeow.Client = GetClient(handler.connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return
	}

	// text
	text := "[" + msgType + "]"

	// context
	quotedId := ""

	// file id, path and status
	fileId := ""
	filePath := ""
	fileStatus := FileStatusNone

	// general
	chatId := GetChatId(client, &messageInfo.Chat, &messageInfo.Sender)
	msgId := messageInfo.ID
	fromMe := messageInfo.IsFromMe
	senderId := GetUserId(client, &messageInfo.Chat, &messageInfo.Sender)
	isSelfChat := IsSelfChat(client, chatId)
	timeSent := int(messageInfo.Timestamp.Unix())
	isRead := IsRead(isSyncRead, isSelfChat, fromMe, messageInfo.Timestamp, GetTimeRead(connId, chatId))
	isEdited := (messageInfo.Edit == "1")

	ResetTypingStatus(connId, chatId, senderId, fromMe, isSyncRead)
	handler.ProcessMessageInfo(messageInfo)

	LOG_TRACE(fmt.Sprintf("Call CWmNewMessagesNotify %s: %s", chatId, text))
	CWmNewMessagesNotify(connId, chatId, msgId, senderId, text, BoolToInt(fromMe), quotedId, fileId, filePath, fileStatus, timeSent,
		BoolToInt(isRead), BoolToInt(isEdited), sortOffset)
}

func ResetTypingStatus(connId int, chatId string, userId string, fromMe bool, isSyncRead bool) {

	// ignore new messages from self and during initial sync
	if fromMe || isSyncRead {
		return
	}

	LOG_TRACE("reset typing status " + strconv.Itoa(connId) + ", " + chatId + ", " + userId)

	// update
	isTyping := false

	LOG_TRACE(fmt.Sprintf("Call CWmNewTypingNotify %t %s %s", isTyping, chatId, userId))
	CWmNewTypingNotify(connId, chatId, userId, BoolToInt(isTyping))
}

func WmInit(path string, proxy string, sendType int) int {

	LOG_DEBUG("init " + filepath.Base(path))

	// create tmp dir
	var tmpPath string = path + "/tmp"
	tmpErr := os.MkdirAll(tmpPath, os.ModePerm)
	if tmpErr != nil {
		LOG_WARNING(fmt.Sprintf("mkdir error %#v", tmpErr))
		return -1
	}

	var ncLogger logger.Loggable = &ncSignalLogger{}
	logger.Setup(&ncLogger)

	ctx := context.TODO()
	dbLog := NcLogger()
	sessionPath := path + "/session.db"
	sqlAddress := fmt.Sprintf("file:%s?_foreign_keys=on", sessionPath)
	container, sqlErr := sqlstore.New(ctx, "sqlite3", sqlAddress, dbLog)
	if sqlErr != nil {
		LOG_WARNING(fmt.Sprintf("sqlite error %#v", sqlErr))
		return -1
	}

	deviceStore, devErr := container.GetFirstDevice(ctx)
	if devErr != nil {
		LOG_WARNING(fmt.Sprintf("dev store error %#v", devErr))
		return -1
	}

	store.DeviceProps.RequireFullSync = proto.Bool(true)
	store.DeviceProps.HistorySyncConfig = &waCompanionReg.DeviceProps_HistorySyncConfig{
		FullSyncDaysLimit:   proto.Uint32(3650),
		FullSyncSizeMbLimit: proto.Uint32(102400),
		StorageQuotaMb:      proto.Uint32(102400),
	}

	store.DeviceProps.PlatformType = waCompanionReg.DeviceProps_FIREFOX.Enum()
	store.DeviceProps.Os = proto.String(GetOSName())

	// create new whatsapp connection
	clientLog := NcLogger()
	client := whatsmeow.NewClient(deviceStore, clientLog)
	if client == nil {
		LOG_WARNING("client error")
		return -1
	}

	// set proxy details
	if len(proxy) > 0 {
		client.SetProxyAddress(proxy)
	}

	// store connection and get id
	var connId int = AddConn(client, path, sendType)

	LOG_DEBUG("connId " + strconv.Itoa(connId))

	return connId
}

// ReadPastedJson reads lines from r until the accumulated content parses as a
// complete JSON value. This allows the user to paste either a single-line or a
// pretty-printed JSON document. It returns an error on EOF or if only blank
// input is provided.
func ReadPastedJson(r io.Reader) ([]byte, error) {
	reader := bufio.NewReader(r)
	var buf strings.Builder
	for {
		line, err := reader.ReadString('\n')
		buf.WriteString(line)
		trimmed := strings.TrimSpace(buf.String())
		if (len(trimmed) > 0) && json.Valid([]byte(trimmed)) {
			return []byte(trimmed), nil
		}
		if err != nil {
			if len(trimmed) == 0 {
				return nil, fmt.Errorf("no passkey response provided")
			}
			return nil, fmt.Errorf("incomplete or invalid passkey response json")
		}
	}
}

// GetPasskeyResponse handles an *events.PairPasskeyRequest by asking the user to
// produce a WebAuthn assertion for the given challenge and reading the resulting
// response json from stdin.
//
// WhatsApp passkey-locked accounts require an assertion signed by the account
// owner's own authenticator, bound to the web.whatsapp.com origin. This cannot
// be produced by nchat itself, so the user must run navigator.credentials.get()
// in a signed-in web.whatsapp.com browser tab and paste the result back here.
// See doc/WMPASSKEY.md for details.
func GetPasskeyResponse(publicKey *types.WebAuthnPublicKey) (*types.WebAuthnResponse, error) {
	pubKeyJson, err := json.Marshal(publicKey)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal passkey request options: %w", err)
	}

	fmt.Printf("\n")
	fmt.Printf("This WhatsApp account requires passkey authentication to link a new device.\n")
	fmt.Printf("nchat cannot access your passkey directly, so please complete these steps:\n")
	fmt.Printf("\n")
	fmt.Printf("1. In a browser, open https://web.whatsapp.com signed in to (or able to\n")
	fmt.Printf("   authenticate with the passkey of) this WhatsApp account.\n")
	fmt.Printf("2. Open the browser developer console (F12 / Cmd-Opt-J) and run:\n")
	fmt.Printf("\n")
	fmt.Printf("   const opts = PublicKeyCredential.parseRequestOptionsFromJSON(%s);\n", string(pubKeyJson))
	fmt.Printf("   const cred = await navigator.credentials.get({ publicKey: opts });\n")
	fmt.Printf("   console.log(JSON.stringify(cred.toJSON()));\n")
	fmt.Printf("\n")
	fmt.Printf("3. Approve the passkey prompt, then copy the single JSON line it prints.\n")
	fmt.Printf("4. Paste that JSON below and press Enter (or press CTRL-C to abort):\n")
	fmt.Printf("\n")

	respJson, err := ReadPastedJson(os.Stdin)
	if err != nil {
		return nil, err
	}

	var resp types.WebAuthnResponse
	if err := json.Unmarshal(respJson, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse pasted passkey response: %w", err)
	}

	return &resp, nil
}

// ConfirmPasskeyHandoff handles an *events.PairPasskeyConfirmation with
// SkipHandoffUX set to false by showing the pairing code and asking the user to
// verify it matches the code shown on their phone before completing pairing.
// When SkipHandoffUX is true the QR channel confirms automatically and this is
// not reached.
func ConfirmPasskeyHandoff(connId int, cli *whatsmeow.Client, confirmation *events.PairPasskeyConfirmation) {
	fmt.Printf("\n")
	fmt.Printf("Verify that your phone shows the following pairing code:\n")
	fmt.Printf("\n")
	fmt.Printf("    %s\n", confirmation.Code)
	fmt.Printf("\n")
	fmt.Printf("Press Enter to confirm the codes match (or press CTRL-C to abort):\n")

	reader := bufio.NewReader(os.Stdin)
	_, _ = reader.ReadString('\n')

	if err := cli.SendPasskeyConfirmation(context.TODO()); err != nil {
		LOG_WARNING(fmt.Sprintf("send passkey confirmation error %#v", err))
		SetState(connId, Disconnected)
	}
}

func WmLogin(connId int) int {

	LOG_DEBUG("login " + strconv.Itoa(connId) + " whatsmeow " + strconv.Itoa(whatsmeowDate))

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// get path and conn
	var path string = GetPath(connId)
	var cli *whatsmeow.Client = GetClient(connId)
	if cli == nil {
		LOG_WARNING("client is nil")
		return -1
	}

	// authenticate if needed, otherwise just connect
	SetState(connId, Connecting)
	var timeoutMs int = 10000 // 10 sec timeout by default (regular connect)

	ch, err := cli.GetQRChannel(context.Background())
	if err != nil {
		if errors.Is(err, whatsmeow.ErrQRStoreContainsID) {
			// This error means that we're already logged in, so ignore it.
		} else {
			LOG_WARNING(fmt.Sprintf("failed to get qr channel %#v", err))
			SetState(connId, Disconnected)
		}
	} else {
		timeoutMs = 60000 // 60 sec timeout during setup / qr code scan

		// prompt before connect, so the timeout does not include the user's choice
		LOG_TRACE(fmt.Sprintf("acquire console"))
		CWmSetProtocolUiControl(connId, 1)

		qrPath := CWmGetQrPath()
		authMethod := PromptAuthMethod(connId)
		usePairingCode := (authMethod == AuthMethodCode)
		useQrImage := (authMethod == AuthMethodQrImage)

		go func() {
			if usePairingCode {
				fmt.Printf("\n")
				fmt.Printf("Open the WhatsApp notification \"Enter code to link new device\" on your phone,\n")
				fmt.Printf("click \"Confirm\" and enter below pairing code on your phone, or press CTRL-C\n")
				fmt.Printf("to abort.\n")
				fmt.Printf("\n")
			} else {
				fmt.Printf("\n")
				fmt.Printf("Open WhatsApp on your phone, click the menu bar and select \"Linked devices\".\n")
				fmt.Printf("Click on \"Link a device\", unlock the phone and aim its camera at the\n")
				fmt.Printf("Qr code displayed on the computer screen.\n")
				fmt.Printf("\n")
				fmt.Printf("Scan the Qr code to authenticate, or press CTRL-C to abort.\n")
			}

			passkeyRequired := false
			for evt := range ch {
				if evt.Event == whatsmeow.QRChannelEventCode {
					if passkeyRequired {
						// Passkey-locked accounts keep emitting QR codes that can
						// never complete pairing, so ignore them once a passkey
						// response has been requested.
						continue
					}
					if usePairingCode {
						ctx := context.TODO()
						phoneNumber := GetPhoneNumberFromPath(path)
						showPushNotification := true
						pairCode, pairErr := cli.PairPhone(ctx, phoneNumber, showPushNotification, whatsmeow.PairClientFirefox, GetClientDisplayName())
						if pairErr != nil {
							LOG_WARNING(fmt.Sprintf("pair phone error %#v", pairErr))
							SetState(connId, Disconnected)
						} else {
							fmt.Printf("Code: %s\n", pairCode)
							fmt.Printf("\n")
						}
					} else {
						if useQrImage {
							qrcode.WriteFile(evt.Code, qrcode.Medium, 512, qrPath)
							ShowImage(qrPath)
						} else {
							ShowQrTerminal(evt.Code)
						}
					}
				} else if evt.Event == whatsmeow.QRChannelEventPasskeyRequest {
					passkeyRequired = true
					SetPasskeyWait(connId, true)
					resp, respErr := GetPasskeyResponse(evt.PasskeyRequest.PublicKey)
					SetPasskeyWait(connId, false)
					if respErr != nil {
						LOG_WARNING(fmt.Sprintf("get passkey response error %#v", respErr))
						SetState(connId, Disconnected)
					} else if sendErr := cli.SendPasskeyResponse(context.TODO(), resp); sendErr != nil {
						LOG_WARNING(fmt.Sprintf("send passkey response error %#v", sendErr))
						SetState(connId, Disconnected)
					} else {
						fmt.Printf("\n")
						fmt.Printf("Passkey response sent, completing pairing...\n")
					}
				} else if evt.Event == whatsmeow.QRChannelEventPasskeyResponse {
					// Reached only when SkipHandoffUX is false; otherwise the QR
					// channel sends the confirmation automatically.
					ConfirmPasskeyHandoff(connId, cli, evt.PasskeyConfirmation)
				} else if evt == whatsmeow.QRChannelSuccess {
					LOG_DEBUG("qr channel event success")
				} else if evt == whatsmeow.QRChannelClientOutdated {
					LOG_WARNING(fmt.Sprintf("qr channel result %#v", evt.Event))
					SetState(connId, Outdated)
				} else {
					LOG_WARNING(fmt.Sprintf("qr channel result %#v", evt.Event))
					SetState(connId, Disconnected)
				}
			}

			// delete temporary image file before another protocol can take the console
			_ = os.Remove(qrPath)

			LOG_TRACE(fmt.Sprintf("release console"))
			CWmSetProtocolUiControl(connId, 0)
		}()
	}

	eventHandler := GetHandler(connId)
	cli.AddEventHandler(eventHandler.HandleEvent)
	err = cli.Connect()
	if err != nil {
		LOG_WARNING(fmt.Sprintf("failed to connect %#v", err))
		CWmClearStatus(connId, FlagConnecting)
		return -1
	}

	LOG_DEBUG("connect ok")

	// wait for result (up to timeout, 100 ms at a time)
	LOG_DEBUG("wait start")
	waitedMs := 0
	for GetState(connId) == Connecting {
		if GetPasskeyWait(connId) {
			// Suspend the pairing timeout while awaiting an interactive passkey
			// response, as that involves a manual browser step by the user.
			waitedMs = 0
		} else if waitedMs >= timeoutMs {
			break
		}
		time.Sleep(100 * time.Millisecond)
		waitedMs += 100
	}
	LOG_DEBUG("wait done")

	// log error on stdout
	if GetState(connId) != Connected {
		LOG_WARNING(fmt.Sprintf("state not connected %#v", GetState(connId)))

		LOG_TRACE(fmt.Sprintf("acquire console"))
		CWmSetProtocolUiControl(connId, 1)

		fmt.Printf("\n")
		if GetState(connId) == Outdated {
			fmt.Printf("ERROR:\n")
			if CWmIsUpgradeSupported() {
				fmt.Printf("WhatsApp client is outdated, please update nchat to a newer version, e.g. using:\n")
				fmt.Printf("nchat --upgrade\n")
				fmt.Printf("See also:\n")
			} else {
				fmt.Printf("WhatsApp client is outdated, please update nchat to a newer version. See:\n")
			}
			fmt.Printf("https://github.com/d99kris/nchat/blob/master/doc/WMOUTDATED.md\n")
		} else {
			fmt.Printf("ERROR:\n")
			fmt.Printf("Please see the log for details.\n")
		}
		fmt.Printf("\n")

		LOG_TRACE(fmt.Sprintf("release console"))
		CWmSetProtocolUiControl(connId, 0)

		CWmClearStatus(connId, FlagConnecting)
		return -1
	}

	LOG_DEBUG("login ok")
	return 0
}

func WmLogout(connId int) int {

	LOG_DEBUG("logout " + strconv.Itoa(connId))

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// get client
	var client *whatsmeow.Client = GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}

	// disconnect
	client.Disconnect()

	// set state
	SetState(connId, Disconnected)

	LOG_DEBUG("logout ok")

	return 0
}

func WmCleanup(connId int) int {

	LOG_DEBUG("cleanup " + strconv.Itoa(connId))
	RemoveConn(connId)
	return 0
}

func WmGetVersion() int {
	return whatsmeowDate
}

func WmGetMessages(connId int, chatId string, limit int, fromMsgId string, owner int) int {
	// not supported in multi-device
	return -1
}

func WmSendMessage(connId int, chatId string, text string, quotedId string, quotedText string, quotedSender string, filePath string, fileType string, editMsgId string, editMsgSent int, mentionsJson string) int {

	LOG_TRACE("send message " + strconv.Itoa(connId) + ", " + chatId + ", " + text + ", " + quotedId + ", " + filePath + ", " + editMsgId)

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// get conn
	var client *whatsmeow.Client = GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}

	// local vars
	var sendErr error
	var message waE2E.Message
	var sendResponse whatsmeow.SendResponse

	// recipient
	chatJid, jidErr := types.ParseJID(chatId)
	if jidErr != nil {
		LOG_WARNING(fmt.Sprintf("jid err %#v", jidErr))
		return -1
	}

	isSend := false
	isEdited := (len(editMsgId) > 0)

	// quote context
	contextInfo := waE2E.ContextInfo{}
	if len(quotedId) > 0 && len(quotedSender) == 0 {
		// an empty participant makes whatsapp notify an unrelated group member
		LOG_WARNING("skip quote " + quotedId + " without sender")
	} else if len(quotedId) > 0 {
		quotedMessage := waE2E.Message{
			Conversation: &quotedText,
		}

		quotedSender = strings.Replace(quotedSender, "@c.us", "@s.whatsapp.net", 1)

		LOG_TRACE("send quoted " + quotedId + ", " + quotedText + ", " + quotedSender)
		contextInfo = waE2E.ContextInfo{
			QuotedMessage: &quotedMessage,
			StanzaID:      &quotedId,
			Participant:   &quotedSender,
		}
	}

	expiration := GetExpiration(connId, chatId)
	if expiration != 0 {
		LOG_TRACE("send expiration " + strconv.FormatUint(uint64(expiration), 10))
		contextInfo.Expiration = &expiration
	}

	// process mentions
	if len(mentionsJson) > 0 {
		var mentions map[string]string
		if jsonErr := json.Unmarshal([]byte(mentionsJson), &mentions); jsonErr == nil {
			var mentionedJids []string
			for name, userId := range mentions {
				// Replace @Name or @[Name] with @<user-local-part> in text
				userJid, parseErr := types.ParseJID(userId)
				if parseErr != nil {
					LOG_WARNING(fmt.Sprintf("mention jid parse err %#v", parseErr))
					continue
				}
				userLocal := userJid.User
				bracketPattern := "@[" + name + "]"
				atPattern := "@" + name
				if strings.Contains(text, bracketPattern) {
					text = strings.Replace(text, bracketPattern, "@"+userLocal, 1)
				} else if strings.Contains(text, atPattern) {
					text = strings.Replace(text, atPattern, "@"+userLocal, 1)
				}
				mentionedJids = append(mentionedJids, userId)
			}
			if len(mentionedJids) > 0 {
				contextInfo.MentionedJID = mentionedJids
			}
		}
	}

	// check message type
	if len(filePath) == 0 {

		// text message
		extendedTextMessage := waE2E.ExtendedTextMessage{
			Text:        &text,
			ContextInfo: &contextInfo,
		}

		message.ExtendedTextMessage = &extendedTextMessage
		isSend = true

	} else {

		var sendType int = GetSendType(connId)
		mimeParts := strings.Split(fileType, "/")
		mimeType := mimeParts[0] // image, text, application, video, etc.
		mimeSubType := ""
		if len(mimeParts) > 1 {
			mimeSubType = mimeParts[1] // webp, mp4, png, etc.
		}

		// sendType == AttachmentSendAsSticker: special handling for sticker/gif formats when no text/quote
		hasQuote := (contextInfo.QuotedMessage != nil)
		hasText := (len(text) > 0)
		isSendAsSpecial := (sendType == AttachmentSendAsSticker) && !hasText && !hasQuote

		if isSendAsSpecial && (mimeSubType == "webp") {

			LOG_TRACE("send sticker " + fileType)
			data, err := os.ReadFile(filePath)
			if err != nil {
				LOG_WARNING(fmt.Sprintf("read file %s err %#v", filePath, err))
				return -1
			}

			uploaded, upErr := client.Upload(context.Background(), data, whatsmeow.MediaImage)
			if upErr != nil {
				LOG_WARNING(fmt.Sprintf("upload error %#v", upErr))
				return -1
			}

			stickerMessage := waE2E.StickerMessage{
				URL:           proto.String(uploaded.URL),
				DirectPath:    proto.String(uploaded.DirectPath),
				MediaKey:      uploaded.MediaKey,
				Mimetype:      proto.String(fileType),
				FileEncSHA256: uploaded.FileEncSHA256,
				FileSHA256:    uploaded.FileSHA256,
				FileLength:    proto.Uint64(uint64(len(data))),
				ContextInfo:   &contextInfo,
			}

			message.StickerMessage = &stickerMessage
			isSend = true

		} else if isSendAsSpecial && (mimeSubType == "mp4" || mimeSubType == "x-m4v") {

			LOG_TRACE("send gif " + fileType)
			data, err := os.ReadFile(filePath)
			if err != nil {
				LOG_WARNING(fmt.Sprintf("read file %s err %#v", filePath, err))
				return -1
			}

			uploaded, upErr := client.Upload(context.Background(), data, whatsmeow.MediaVideo)
			if upErr != nil {
				LOG_WARNING(fmt.Sprintf("upload error %#v", upErr))
				return -1
			}

			thumbnail, width, height, seconds := GetVideoThumbnail(filePath)
			videoMessage := waE2E.VideoMessage{
				URL:              proto.String(uploaded.URL),
				DirectPath:       proto.String(uploaded.DirectPath),
				MediaKey:         uploaded.MediaKey,
				Mimetype:         proto.String(fileType),
				FileEncSHA256:    uploaded.FileEncSHA256,
				FileSHA256:       uploaded.FileSHA256,
				FileLength:       proto.Uint64(uint64(len(data))),
				StreamingSidecar: uploaded.StreamingSidecar,
				GifPlayback:      proto.Bool(true),
				JPEGThumbnail:    thumbnail,
				ContextInfo:      &contextInfo,
			}
			if (width > 0) && (height > 0) {
				videoMessage.Width = proto.Uint32(width)
				videoMessage.Height = proto.Uint32(height)
			}
			if seconds > 0 {
				videoMessage.Seconds = proto.Uint32(seconds)
			}

			message.VideoMessage = &videoMessage
			isSend = true

		} else if (sendType >= AttachmentSendAsType) && (mimeType == "audio") {

			LOG_TRACE("send audio " + fileType)
			data, err := os.ReadFile(filePath)
			if err != nil {
				LOG_WARNING(fmt.Sprintf("read file %s err %#v", filePath, err))
				return -1
			}

			uploaded, upErr := client.Upload(context.Background(), data, whatsmeow.MediaAudio)
			if upErr != nil {
				LOG_WARNING(fmt.Sprintf("upload error %#v", upErr))
				return -1
			}

			audioMime := fileType
			if fileType == "audio/ogg" {
				audioMime = "audio/ogg; codecs=opus"
			}

			audioMessage := waE2E.AudioMessage{
				URL:           proto.String(uploaded.URL),
				DirectPath:    proto.String(uploaded.DirectPath),
				MediaKey:      uploaded.MediaKey,
				Mimetype:      proto.String(audioMime),
				FileEncSHA256: uploaded.FileEncSHA256,
				FileSHA256:    uploaded.FileSHA256,
				FileLength:    proto.Uint64(uint64(len(data))),
				ContextInfo:   &contextInfo,
			}

			message.AudioMessage = &audioMessage
			isSend = true

		} else if (sendType >= AttachmentSendAsType) && (mimeType == "video") {

			videoMessage := waE2E.VideoMessage{}

			if len(editMsgId) > 0 {

				LOG_TRACE("edit video caption " + fileType)
				videoMessage = waE2E.VideoMessage{
					Caption: proto.String(text),
				}
				isEdited = true

			} else {

				LOG_TRACE("send video " + fileType)
				data, err := os.ReadFile(filePath)
				if err != nil {
					LOG_WARNING(fmt.Sprintf("read file %s err %#v", filePath, err))
					return -1
				}

				uploaded, upErr := client.Upload(context.Background(), data, whatsmeow.MediaVideo)
				if upErr != nil {
					LOG_WARNING(fmt.Sprintf("upload error %#v", upErr))
					return -1
				}

				thumbnail, width, height, seconds := GetVideoThumbnail(filePath)
				videoMessage = waE2E.VideoMessage{
					Caption:          proto.String(text),
					URL:              proto.String(uploaded.URL),
					DirectPath:       proto.String(uploaded.DirectPath),
					MediaKey:         uploaded.MediaKey,
					Mimetype:         proto.String(fileType),
					FileEncSHA256:    uploaded.FileEncSHA256,
					FileSHA256:       uploaded.FileSHA256,
					FileLength:       proto.Uint64(uint64(len(data))),
					StreamingSidecar: uploaded.StreamingSidecar,
					JPEGThumbnail:    thumbnail,
					ContextInfo:      &contextInfo,
				}
				if (width > 0) && (height > 0) {
					videoMessage.Width = proto.Uint32(width)
					videoMessage.Height = proto.Uint32(height)
				}
				if seconds > 0 {
					videoMessage.Seconds = proto.Uint32(seconds)
				}
			}

			message.VideoMessage = &videoMessage
			isSend = true

		} else if (sendType >= AttachmentSendAsType) && (mimeType == "image") {

			imageMessage := waE2E.ImageMessage{}

			if len(editMsgId) > 0 {

				LOG_TRACE("edit image caption " + fileType)
				imageMessage = waE2E.ImageMessage{
					Caption: proto.String(text),
				}
				isEdited = true

			} else {

				LOG_TRACE("send image " + fileType)
				data, err := os.ReadFile(filePath)
				if err != nil {
					LOG_WARNING(fmt.Sprintf("read file %s err %#v", filePath, err))
					return -1
				}

				uploaded, upErr := client.Upload(context.Background(), data, whatsmeow.MediaImage)
				if upErr != nil {
					LOG_WARNING(fmt.Sprintf("upload error %#v", upErr))
					return -1
				}

				thumbnail, width, height := GetImageThumbnail(data)
				imageMessage = waE2E.ImageMessage{
					Caption:       proto.String(text),
					URL:           proto.String(uploaded.URL),
					DirectPath:    proto.String(uploaded.DirectPath),
					MediaKey:      uploaded.MediaKey,
					Mimetype:      proto.String(fileType),
					FileEncSHA256: uploaded.FileEncSHA256,
					FileSHA256:    uploaded.FileSHA256,
					FileLength:    proto.Uint64(uint64(len(data))),
					JPEGThumbnail: thumbnail,
					ContextInfo:   &contextInfo,
				}
				if (width > 0) && (height > 0) {
					imageMessage.Width = proto.Uint32(width)
					imageMessage.Height = proto.Uint32(height)
				}
			}

			message.ImageMessage = &imageMessage
			isSend = true

		} else {

			documentMessage := waE2E.DocumentMessage{}

			if len(editMsgId) > 0 {

				LOG_TRACE("edit document caption " + fileType)
				documentMessage = waE2E.DocumentMessage{
					Caption: proto.String(text),
				}
				isEdited = true

			} else {

				LOG_TRACE("send document " + fileType)
				data, err := os.ReadFile(filePath)
				if err != nil {
					LOG_WARNING(fmt.Sprintf("read file %s err %#v", filePath, err))
					return -1
				}

				uploaded, upErr := client.Upload(context.Background(), data, whatsmeow.MediaDocument)
				if upErr != nil {
					LOG_WARNING(fmt.Sprintf("upload error %#v", upErr))
					return -1
				}

				fileName := filepath.Base(filePath)

				documentMessage = waE2E.DocumentMessage{
					Caption:       proto.String(text),
					URL:           proto.String(uploaded.URL),
					DirectPath:    proto.String(uploaded.DirectPath),
					MediaKey:      uploaded.MediaKey,
					Mimetype:      proto.String(fileType),
					FileEncSHA256: uploaded.FileEncSHA256,
					FileSHA256:    uploaded.FileSHA256,
					FileLength:    proto.Uint64(uint64(len(data))),
					FileName:      proto.String(fileName),
					ContextInfo:   &contextInfo,
				}
			}

			message.DocumentMessage = &documentMessage
			isSend = true
		}
	}

	if isSend {

		if len(editMsgId) > 0 {
			// edit message
			sendResponse, sendErr =
				client.SendMessage(context.Background(), chatJid, client.BuildEdit(chatJid, editMsgId, &message))

		} else {
			// send message
			sendResponse, sendErr = client.SendMessage(context.Background(), chatJid, &message)

		}
	}

	// log any error
	if sendErr != nil {
		LOG_WARNING(fmt.Sprintf("send message error %#v", sendErr))
		return -1
	} else {
		LOG_TRACE(fmt.Sprintf("send message ok"))

		// messageInfo
		var messageInfo types.MessageInfo
		messageInfo.Chat = chatJid
		messageInfo.IsFromMe = true
		if client.Store.ID != nil {
			messageInfo.Sender = *client.Store.ID
		}
		if isEdited {
			messageInfo.Edit = "1"
		}

		if len(editMsgId) > 0 {
			messageInfo.ID = editMsgId
			messageInfo.Timestamp = time.Unix(int64(editMsgSent), 0)
		} else {
			messageInfo.ID = sendResponse.ID
			messageInfo.Timestamp = sendResponse.Timestamp
		}

		isSyncRead := false
		handler := GetHandler(connId)
		handler.HandleMessage(messageInfo, &message, isSyncRead, SortOffsetLive)
	}

	return 0
}

func WmGetGroupMembers(connId int, chatId string) int {

	LOG_TRACE("get group members " + strconv.Itoa(connId) + ", " + chatId)

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// get client
	var client *whatsmeow.Client = GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}

	// parse chat JID
	chatJid, jidErr := types.ParseJID(chatId)
	if jidErr != nil {
		LOG_WARNING(fmt.Sprintf("jid err %#v", jidErr))
		return -1
	}

	if chatJid.Server != types.GroupServer {
		LOG_WARNING("not a group chat")
		return -1
	}

	// get group info
	ctx := context.TODO()
	groupInfo, groupErr := client.GetGroupInfo(ctx, chatJid)
	if groupErr != nil {
		LOG_WARNING(fmt.Sprintf("get group info failed %#v", groupErr))
		return -1
	}

	type MemberInfo struct {
		Id   string `json:"id"`
		Name string `json:"name"`
	}
	var members []MemberInfo
	for _, participant := range groupInfo.Participants {
		memberId := StrFromJid(participant.JID)
		memberName := GetContactName(connId, memberId)
		members = append(members, MemberInfo{Id: memberId, Name: memberName})
	}
	membersJsonBytes, jsonErr := json.Marshal(members)
	if jsonErr != nil {
		LOG_WARNING(fmt.Sprintf("marshal group members err %#v", jsonErr))
		return -1
	}
	CWmNewGroupMembersNotify(connId, chatId, string(membersJsonBytes))

	return 0
}

func WmGetContacts(connId int) int {

	LOG_TRACE("get contacts " + strconv.Itoa(connId))

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// get client
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}

	// sync contacts
	err := client.FetchAppState(context.TODO(), appstate.WAPatchCriticalUnblockLow, true, false)
	if err != nil {
		LOG_WARNING(fmt.Sprintf("fetch contacts app state failed %#v", err))
	}

	// get contacts
	GetContacts(connId)

	return 0
}

func WmGetStatus(connId int, userId string) int {

	LOG_TRACE("get status " + strconv.Itoa(connId) + ", " + userId)

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// get client
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}

	// ignore presence requests before connected
	if GetState(connId) != Connected {
		return -1
	}

	// ignore presence requests for groups
	userJid, _ := types.ParseJID(userId)
	if userJid.Server == types.GroupServer {
		return -1
	}

	// ignore presence requests for self
	isSelfUser := IsSelfUser(client, userId)
	if isSelfUser {
		return -1
	}

	// subscribe user presence, and remember it for resubscribe after reconnect
	AddSubscribed(connId, userJid)
	err := SubscribeUserPresence(client, userJid)

	// log any error
	if err != nil {
		LOG_WARNING(fmt.Sprintf("get user status error %#v", err))
		return -1
	} else {
		LOG_TRACE(fmt.Sprintf("get user status ok"))
	}

	return 0
}

func WmMarkMessageRead(connId int, chatId string, senderId string, msgId string) int {

	LOG_TRACE("mark message read " + strconv.Itoa(connId) + ", " + chatId + ", " + senderId + ", " + msgId)

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// get client
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}

	// mark read
	msgIds := []types.MessageID{
		msgId,
	}
	timeRead := time.Now()
	chatJid, _ := types.ParseJID(chatId)
	senderJid, _ := types.ParseJID(senderId)
	ctx := context.TODO()
	err := client.MarkRead(ctx, msgIds, timeRead, chatJid, senderJid)

	// store time
	SetTimeRead(connId, chatId, timeRead)

	// log any error
	if err != nil {
		LOG_WARNING(fmt.Sprintf("mark message read error %#v", err))
		return -1
	} else {
		LOG_TRACE(fmt.Sprintf("mark message read ok %#v", msgId))
	}

	return 0
}

func WmDeleteMessage(connId int, chatId string, senderId string, msgId string) int {

	LOG_TRACE("delete message " + strconv.Itoa(connId) + ", " + chatId + ", " + msgId)

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// get client
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}

	chatJid, _ := types.ParseJID(chatId)
	senderJid, _ := types.ParseJID(senderId)

	// skip deleting messages sent by others in private chat
	isGroup := (chatJid.Server == types.GroupServer)
	isFromSelf := IsSelfUser(client, senderId)
	if !isFromSelf && !isGroup {
		LOG_TRACE(fmt.Sprintf("delete message isGroup %t isFromSelf %t skip %#v",
			isGroup, isFromSelf, msgId))
		return -1
	}

	// delete message
	_, err := client.SendMessage(context.Background(), chatJid, client.BuildRevoke(chatJid, senderJid, msgId),
		whatsmeow.SendRequestExtra{Peer: false, Timeout: 3 * time.Second})

	// log any error
	if err != nil {
		LOG_WARNING(fmt.Sprintf("delete message error %#v", err))
		return -1
	} else {
		LOG_TRACE(fmt.Sprintf("delete message ok %#v", msgId))
	}

	return 0
}

func WmDeleteChat(connId int, chatId string) int {

	LOG_TRACE("delete chat " + strconv.Itoa(connId) + ", " + chatId)

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// get client
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}

	// get chat jid
	chatJid, _ := types.ParseJID(chatId)

	// leave / delete
	if chatJid.Server == types.GroupServer {
		// if group, exit it
		ctx := context.TODO()
		err := client.LeaveGroup(ctx, chatJid)

		// log any error
		if err != nil {
			LOG_WARNING(fmt.Sprintf("leave group error %s %#v", chatId, err))
			return -1
		} else {
			LOG_TRACE(fmt.Sprintf("leave group ok (but not deleted) %s", chatId))
		}
	} else {
		// if private, log warning (function not supported by underlying library)
		LOG_WARNING(fmt.Sprintf("delete chat not supported %s", chatId))
	}

	return 0
}

func WmArchiveChat(connId int, chatId string, isArchived int) int {

	LOG_TRACE("archive chat " + strconv.Itoa(connId) + ", " + chatId + ", " + strconv.Itoa(isArchived))

	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}
	chatJid, _ := types.ParseJID(chatId)
	archived := isArchived != 0

	ctx := context.TODO()
	err := client.SendAppState(ctx, appstate.BuildArchive(chatJid, archived, time.Time{}, nil))
	if err != nil {
		LOG_WARNING(fmt.Sprintf("archive chat error %s %#v", chatId, err))
		return -1
	}

	LOG_TRACE(fmt.Sprintf("archive chat ok %s %t", chatId, archived))
	return 0
}

func WmPinChat(connId int, chatId string, isPinned int) int {

	LOG_TRACE("pin chat " + strconv.Itoa(connId) + ", " + chatId + ", " + strconv.Itoa(isPinned))

	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}
	chatJid, _ := types.ParseJID(chatId)
	pin := isPinned != 0

	ctx := context.TODO()
	err := client.SendAppState(ctx, appstate.BuildPin(chatJid, pin))
	if err != nil {
		LOG_WARNING(fmt.Sprintf("pin chat error %s %#v", chatId, err))
		return -1
	}

	LOG_TRACE(fmt.Sprintf("pin chat ok %s %t", chatId, pin))
	return 0
}

func WmSendTyping(connId int, chatId string, isTyping int) int {

	LOG_TRACE("send typing " + strconv.Itoa(connId) + ", " + chatId + ", " + strconv.Itoa(isTyping))

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// get client
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}

	// do not send typing to self chat
	isSelfChat := IsSelfChat(client, chatId)
	if isSelfChat {
		return 0
	}

	// set presence
	var chatPresence types.ChatPresence = types.ChatPresencePaused
	if isTyping == 1 {
		chatPresence = types.ChatPresenceComposing
	}

	var chatPresenceMedia types.ChatPresenceMedia = types.ChatPresenceMediaText
	chatJid, _ := types.ParseJID(chatId)
	ctx := context.TODO()
	err := client.SendChatPresence(ctx, chatJid, chatPresence, chatPresenceMedia)

	// log any error
	if err != nil {
		LOG_WARNING(fmt.Sprintf("send typing error %#v", err))
		return -1
	} else {
		LOG_TRACE(fmt.Sprintf("send typing ok"))
	}

	return 0
}

func SendPresence(connId int, client *whatsmeow.Client, isOnline int) {
	var presence types.Presence = types.PresenceUnavailable
	if isOnline == 1 {
		presence = types.PresenceAvailable
	}

	ctx := context.TODO()
	err := client.SendPresence(ctx, presence)
	if err != nil {
		LOG_WARNING("Failed to send presence")
	} else {
		LOG_TRACE("Sent presence ok")
		if isOnline == 1 {
			CWmClearStatus(connId, FlagAway)
		} else {
			CWmSetStatus(connId, FlagAway)
		}
	}
}

func WmSendStatus(connId int, isOnline int) int {

	LOG_TRACE("send status " + strconv.Itoa(connId) + ", " + strconv.Itoa(isOnline))

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// get client
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}

	// remember presence for resend after reconnect
	SetPresence(connId, isOnline)

	// bail out if no push name yet
	if len(client.Store.PushName) == 0 {
		return -1
	}

	SendPresence(connId, client, isOnline)

	return 0
}

func WmDownloadFile(connId int, chatId string, msgId string, fileId string, action int) int {

	LOG_TRACE("download file " + strconv.Itoa(connId) + ", " + chatId + ", " + msgId + ", " + fileId)

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// download file
	filePath, fileStatus := DownloadFromFileId(connId, fileId)

	// notify result (pass fileId back so the attachment stays re-downloadable if its file is
	// later removed, ex: when the profile tmp dir is cleared between sessions)
	CWmNewMessageFileNotify(connId, chatId, msgId, fileId, filePath, fileStatus, action)

	return 0
}

func WmSendReaction(connId int, chatId string, senderId string, msgId string, emoji string) int {

	LOG_TRACE("send reaction " + strconv.Itoa(connId) + ", " + chatId + ", " + msgId + ", \"" + emoji + "\"")

	// sanity check arg
	if connId == -1 {
		LOG_WARNING("invalid connId")
		return -1
	}

	// get client
	client := GetClient(connId)
	if client == nil {
		LOG_WARNING("client is nil")
		return -1
	}

	// send reaction
	chatJid, _ := types.ParseJID(chatId)
	senderJid, _ := types.ParseJID(senderId)
	_, sendErr :=
		client.SendMessage(context.Background(), chatJid, client.BuildReaction(chatJid, senderJid, msgId, emoji))

	if sendErr != nil {
		LOG_WARNING(fmt.Sprintf("send reaction error %#v", sendErr))
		return -1
	} else {
		LOG_TRACE(fmt.Sprintf("send reaction ok"))
		fromMe := true //messageInfo.IsFromMe
		CWmNewMessageReactionNotify(connId, chatId, msgId, senderId, emoji, BoolToInt(fromMe))
	}

	return 0
}
