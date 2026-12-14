// messagecache.cpp
//
// Copyright (c) 2020-2026 Kristofer Berggren
// All rights reserved.
//
// nchat is distributed under the MIT license, see LICENSE for details.

#include "messagecache.h"

#include <fstream>
#include <iostream>
#include <iterator>
#include <map>
#include <sstream>
#include <utility>

#include <sqlite_modern_cpp.h>

#include "appconfig.h"
#include "cacheutil.h"
#include "log.h"
#include "fileutil.h"
#include "protocolutil.h"
#include "serialization.h"
#include "sqlitehelp.h"
#include "strutil.h"
#include "timeutil.h"

std::function<void(std::shared_ptr<ServiceMessage>)> MessageCache::m_MessageHandler;
std::mutex MessageCache::m_DbMutex;
std::map<std::string, std::unique_ptr<sqlite::database>> MessageCache::m_Dbs;
std::unordered_map<std::string, bool> MessageCache::m_CheckSequence;
std::unordered_map<std::string, std::unordered_map<std::string, bool>> MessageCache::m_UpdatedSequence;
bool MessageCache::m_Running = false;
std::thread MessageCache::m_Thread;
std::mutex MessageCache::m_QueueMutex;
std::condition_variable MessageCache::m_CondVar;
std::deque<std::shared_ptr<MessageCache::Request>> MessageCache::m_Queue;
std::string MessageCache::m_HistoryDir;
bool MessageCache::m_CacheEnabled = true;
bool MessageCache::m_CacheReadOnly = false;

static const std::string s_TableContacts = "contacts2";
static const std::string s_TableChats = "chats2";
static const std::string s_TableMessages = "messages";

// Ends a transaction that failed midway, as later writes would otherwise be performed within it and
// never be committed.
static void RollbackTransaction(sqlite::database& p_Db)
{
  try
  {
    p_Db << "ROLLBACK;";
  }
  catch (const sqlite::sqlite_exception&)
  {
    // no transaction active
  }
}

void MessageCache::Init()
{
  m_CacheEnabled = AppConfig::GetBool("cache_enabled");

  if (!m_CacheEnabled) return;

  static const int dirVersion = 6;
  m_HistoryDir = FileUtil::GetApplicationDir() + "/history";
  FileUtil::InitDirVersion(m_HistoryDir, dirVersion);

  std::unique_lock<std::mutex> lock(m_QueueMutex);
  if (!m_Running)
  {
    m_Running = true;
    m_Thread = std::thread(MessageCache::Process);
  }
}

void MessageCache::Cleanup()
{
  if (!m_CacheEnabled) return;

  if (m_Running)
  {
    {
      std::unique_lock<std::mutex> lock(m_QueueMutex);
      m_Running = false;
      m_CondVar.notify_one();
    }
    m_Thread.join();
  }

  {
    std::unique_lock<std::mutex> lock(m_DbMutex);
    m_MessageHandler = nullptr;
    m_Dbs.clear();
  }
}

void MessageCache::SetMessageHandler(const std::function<void(std::shared_ptr<ServiceMessage>)>& p_MessageHandler)
{
  if (!m_CacheEnabled) return;

  std::unique_lock<std::mutex> lock(m_DbMutex);
  m_MessageHandler = p_MessageHandler;
}

void MessageCache::AddFromServiceMessage(const std::string& p_ProfileId,
                                         std::shared_ptr<ServiceMessage> p_ServiceMessage)
{
  switch (p_ServiceMessage->GetMessageType())
  {
    case NewChatsNotifyType:
      {
        std::shared_ptr<NewChatsNotify> newChatsNotify =
          std::static_pointer_cast<NewChatsNotify>(p_ServiceMessage);
        MessageCache::AddChats(p_ProfileId, newChatsNotify->chatInfos);
      }
      break;

    case NewContactsNotifyType:
      {
        std::shared_ptr<NewContactsNotify> newContactsNotify =
          std::static_pointer_cast<NewContactsNotify>(p_ServiceMessage);
        MessageCache::AddContacts(p_ProfileId, newContactsNotify->fullSync, newContactsNotify->contactInfos);
      }
      break;

    case NewMessagesNotifyType:
      {
        std::shared_ptr<NewMessagesNotify> newMessagesNotify =
          std::static_pointer_cast<NewMessagesNotify>(p_ServiceMessage);
        if (newMessagesNotify->success && !newMessagesNotify->cached)
        {
          if (newMessagesNotify->sequence)
          {
            MessageCache::AddMessages(p_ProfileId, newMessagesNotify->chatId,
                                      newMessagesNotify->fromMsgId, newMessagesNotify->chatMessages);
          }
          else
          {
            // Out-of-sequence messages (e.g. refetched after edit) only update already cached messages
            MessageCache::UpdateMessages(p_ProfileId, newMessagesNotify->chatId,
                                         newMessagesNotify->chatMessages);
          }
        }
      }
      break;

    case MarkMessageReadNotifyType:
      {
        std::shared_ptr<MarkMessageReadNotify> markMessageReadNotify =
          std::static_pointer_cast<MarkMessageReadNotify>(p_ServiceMessage);
        MessageCache::UpdateMessageIsRead(p_ProfileId, markMessageReadNotify->chatId,
                                          markMessageReadNotify->msgId, true);
      }
      break;

    case DeleteMessageNotifyType:
      {
        std::shared_ptr<DeleteMessageNotify> deleteMessageNotify =
          std::static_pointer_cast<DeleteMessageNotify>(p_ServiceMessage);
        if (deleteMessageNotify->success)
        {
          MessageCache::DeleteOneMessage(p_ProfileId, deleteMessageNotify->chatId, deleteMessageNotify->msgId);
        }
      }
      break;

    case DeleteChatNotifyType:
      {
        std::shared_ptr<DeleteChatNotify> deleteChatNotify =
          std::static_pointer_cast<DeleteChatNotify>(p_ServiceMessage);
        if (deleteChatNotify->success)
        {
          MessageCache::DeleteChat(p_ProfileId, deleteChatNotify->chatId);
        }
      }
      break;

    case NewMessageStatusNotifyType:
      {
        std::shared_ptr<NewMessageStatusNotify> newMessageStatusNotify =
          std::static_pointer_cast<NewMessageStatusNotify>(p_ServiceMessage);
        MessageCache::UpdateMessageIsRead(p_ProfileId, newMessageStatusNotify->chatId,
                                          newMessageStatusNotify->msgId, newMessageStatusNotify->isRead);
      }
      break;

    case NewMessageIsPinnedNotifyType:
      {
        std::shared_ptr<NewMessageIsPinnedNotify> newMessageIsPinnedNotify =
          std::static_pointer_cast<NewMessageIsPinnedNotify>(p_ServiceMessage);
        MessageCache::UpdateMessageIsPinned(p_ProfileId, newMessageIsPinnedNotify->chatId,
                                            newMessageIsPinnedNotify->msgId,
                                            newMessageIsPinnedNotify->isPinned);
      }
      break;

    case NewMessageFileNotifyType:
      {
        std::shared_ptr<NewMessageFileNotify> newMessageFileNotify =
          std::static_pointer_cast<NewMessageFileNotify>(p_ServiceMessage);
        MessageCache::UpdateMessageFileInfo(p_ProfileId, newMessageFileNotify->chatId,
                                            newMessageFileNotify->msgId, newMessageFileNotify->fileInfo);
      }
      break;

    case NewMessageReactionsNotifyType:
      {
        std::shared_ptr<NewMessageReactionsNotify> newMessageReactionsNotify =
          std::static_pointer_cast<NewMessageReactionsNotify>(p_ServiceMessage);
        MessageCache::UpdateMessageReactions(p_ProfileId, newMessageReactionsNotify->chatId,
                                             newMessageReactionsNotify->msgId, newMessageReactionsNotify->reactions);
      }
      break;

    case UpdateMuteNotifyType:
      {
        std::shared_ptr<UpdateMuteNotify> updateMuteNotify = std::static_pointer_cast<UpdateMuteNotify>(
          p_ServiceMessage);
        if (updateMuteNotify->success)
        {
          MessageCache::UpdateMute(p_ProfileId, updateMuteNotify->chatId, updateMuteNotify->isMuted);
        }
      }
      break;

    case UpdatePinNotifyType:
      {
        std::shared_ptr<UpdatePinNotify> updatePinNotify = std::static_pointer_cast<UpdatePinNotify>(
          p_ServiceMessage);
        if (updatePinNotify->success)
        {
          MessageCache::UpdatePin(p_ProfileId, updatePinNotify->chatId, updatePinNotify->isPinned,
                                  updatePinNotify->timePinned);
        }
      }
      break;

    case UpdateArchivedNotifyType:
      {
        std::shared_ptr<UpdateArchivedNotify> updateArchivedNotify = std::static_pointer_cast<UpdateArchivedNotify>(
          p_ServiceMessage);
        if (updateArchivedNotify->success)
        {
          MessageCache::UpdateArchived(p_ProfileId, updateArchivedNotify->chatId, updateArchivedNotify->isArchived);
        }
      }
      break;

    case MoveChatNotifyType:
      {
        std::shared_ptr<MoveChatNotify> moveChatNotify = std::static_pointer_cast<MoveChatNotify>(p_ServiceMessage);
        MessageCache::MoveChat(p_ProfileId, moveChatNotify->chatId, moveChatNotify->newChatId);
      }
      break;

    case ResetChatHistoryNotifyType:
      {
        std::shared_ptr<ResetChatHistoryNotify> resetChatHistoryNotify =
          std::static_pointer_cast<ResetChatHistoryNotify>(p_ServiceMessage);
        MessageCache::ResetSequence(p_ProfileId, resetChatHistoryNotify->chatId);
      }
      break;

    case NewGroupMembersNotifyType:
      {
        std::shared_ptr<NewGroupMembersNotify> newGroupMembersNotify =
          std::static_pointer_cast<NewGroupMembersNotify>(p_ServiceMessage);
        std::vector<std::string> memberIds;
        for (const auto& ci : newGroupMembersNotify->contactInfos)
        {
          memberIds.push_back(ci.id);
        }
        MessageCache::AddGroupMembers(p_ProfileId, newGroupMembersNotify->chatId, memberIds);
        std::vector<ContactInfo> namedContacts;
        for (const auto& ci : newGroupMembersNotify->contactInfos)
        {
          if (!ci.name.empty())
          {
            namedContacts.push_back(ci);
          }
        }
        if (!namedContacts.empty())
        {
          MessageCache::AddContacts(p_ProfileId, false /*p_FullSync*/, namedContacts);
        }
      }
      break;

    default:
      break;
  }
}

void MessageCache::AddProfile(const std::string& p_ProfileId, bool p_CheckSequence, int p_DirVersion, bool p_IsSetup,
                              bool p_AllowReadOnly, bool* p_IsRemoved /*= nullptr*/)
{
  if (!m_CacheEnabled) return;

  std::unique_lock<std::mutex> lock(m_DbMutex);
  if (m_Dbs.count(p_ProfileId) > 0)
  {
    LOG_WARNING("profile %s already added", p_ProfileId.c_str());
    return;
  }

  m_CheckSequence[p_ProfileId] = p_CheckSequence;

  const std::string& dbDir = m_HistoryDir + "/" + p_ProfileId;
  if (p_IsSetup)
  {
    FileUtil::RmDir(dbDir);
  }

  // @todo: remove MkDir once WmChat::s_CacheDirVersion is bumped from 0, as InitDirVersion will create it
  FileUtil::MkDir(dbDir);
  FileUtil::InitDirVersion(dbDir, p_DirVersion);

  const std::string& dbPath = dbDir + "/db.sqlite";

  // If db file does not exist and we are not performing setup, it means db dir version has been bumped
  // and directory cleared, or user has manually deleted the db dir/file. In this case indicate to
  // protocol, as some need to perform reinit to fetch chats.
  if (p_IsRemoved != nullptr)
  {
    *p_IsRemoved = (!FileUtil::Exists(dbPath) && !p_IsSetup);
  }

  m_CacheReadOnly = p_AllowReadOnly && AppConfig::GetBool("cache_read_only");
  if (m_CacheReadOnly)
  {
    LOG_WARNING("cache read only");
  }

  auto openDb = [&]()
  {
    if (m_CacheReadOnly)
    {
      std::string tmpDbPath = dbPath + ".tmp";
      FileUtil::CopyFile(dbPath, tmpDbPath);
      m_Dbs[p_ProfileId].reset(new sqlite::database(tmpDbPath));
    }
    else
    {
      m_Dbs[p_ProfileId].reset(new sqlite::database(dbPath));
    }
  };

  openDb();
  if (!m_Dbs[p_ProfileId]) return;

  // Discard a corrupt db and start over with an empty one, indicating removal to protocol so it can
  // perform reinit to fetch chats. Other errors are left to be handled by the schema setup below.
  try
  {
    int64_t tableCount = 0;
    *m_Dbs[p_ProfileId] << "SELECT COUNT(*) FROM sqlite_master;" >> tableCount;
  }
  catch (const sqlite::sqlite_exception& ex)
  {
    const int code = ex.get_code();
    if ((code == SQLITE_CORRUPT) || (code == SQLITE_NOTADB))
    {
      LOG_WARNING("cache db corrupt (%d: \"%s\"), removing %s", code, ex.what(), dbDir.c_str());
      m_Dbs[p_ProfileId].reset();
      FileUtil::RmDir(dbDir);
      FileUtil::MkDir(dbDir);
      FileUtil::InitDirVersion(dbDir, p_DirVersion);
      if (p_IsRemoved != nullptr)
      {
        *p_IsRemoved = !p_IsSetup;
      }

      openDb();
      if (!m_Dbs[p_ProfileId]) return;
    }
  }

  try
  {
    *m_Dbs[p_ProfileId] << "PRAGMA synchronous = FULL";
    *m_Dbs[p_ProfileId] << "PRAGMA journal_mode = DELETE";

    // Custom function used by find, as sqlite's built-in lower() only handles ascii
    m_Dbs[p_ProfileId]->define("ncfold", [](std::string p_Str) -> std::string
    {
      return StrUtil::ToFold(p_Str);
    });

    // note: use actual table names instead if variables during schema setup / update

    // fresh database will get version 0
    // existing legacy database will get version 3 (as the three tables existed)
    // existing modern database will have its stored version 4 or newer
    *m_Dbs[p_ProfileId] << "CREATE TABLE IF NOT EXISTS version AS "
      "SELECT COUNT(name) AS schema FROM sqlite_master WHERE TYPE='table' AND "
      "(name='contacts2' OR name='chats2' OR name='messages');";

    // *INDENT-OFF*
    int64_t schemaVersion = 0;
    *m_Dbs[p_ProfileId] << "SELECT schema FROM version;" >>
      [&](const int64_t& schema)
      {
        schemaVersion = schema;
      };
    // *INDENT-ON*

    LOG_DEBUG("detected db schema %d", schemaVersion);

    if (schemaVersion < 3)
    {
      LOG_INFO("create base db schema");

      *m_Dbs[p_ProfileId] << "CREATE TABLE IF NOT EXISTS messages ("
        "chatId TEXT,"
        "id TEXT,"
        "senderId TEXT,"
        "text TEXT,"
        "quotedId TEXT,"
        "quotedText TEXT,"
        "quotedSender TEXT,"
        "fileInfo TEXT,"
        "fileStatus INT,"
        "fileType TEXT,"
        "timeSent INT,"
        "isOutgoing INT,"
        "isRead INT,"
        "UNIQUE(chatId, id) ON CONFLICT REPLACE"
        ");";

      *m_Dbs[p_ProfileId] << "CREATE TABLE IF NOT EXISTS contacts2 ("
        "id TEXT,"
        "name TEXT,"
        "phone TEXT,"
        "isSelf INT,"
        "UNIQUE(id) ON CONFLICT REPLACE"
        ");";

      *m_Dbs[p_ProfileId] << "CREATE TABLE IF NOT EXISTS chats2 ("
        "id TEXT,"
        "isMuted INT,"
        "UNIQUE(id) ON CONFLICT REPLACE"
        ");";

      schemaVersion = 3;
      *m_Dbs[p_ProfileId] << "UPDATE version "
        "SET schema=?;" << schemaVersion;
    }

    if (schemaVersion == 3)
    {
      LOG_INFO("update db schema 3 to 4");

      *m_Dbs[p_ProfileId] << "ALTER TABLE messages ADD COLUMN "
        "reactions BLOB;";

      schemaVersion = 4;
      *m_Dbs[p_ProfileId] << "UPDATE version "
        "SET schema=?;" << schemaVersion;
    }

    if (schemaVersion == 4)
    {
      LOG_INFO("update db schema 4 to 5");

      *m_Dbs[p_ProfileId] << "ALTER TABLE chats2 ADD COLUMN isPinned INT;";
      *m_Dbs[p_ProfileId] << "ALTER TABLE chats2 ADD COLUMN lastMessageTime INT;";

      schemaVersion = 5;
      *m_Dbs[p_ProfileId] << "UPDATE version "
        "SET schema=?;" << schemaVersion;
    }

    if (schemaVersion == 5)
    {
      LOG_INFO("update db schema 5 to 6");

      *m_Dbs[p_ProfileId] << "ALTER TABLE messages ADD COLUMN "
        "isSequence INT DEFAULT 1;";

      if (m_CheckSequence[p_ProfileId])
      {
        // For sequence checking protocols (ex. tg) set to zero to 'invalidate' existing cache, but
        // skip purging of the cache, to cater for export/search purposes.
        *m_Dbs[p_ProfileId] << "UPDATE messages SET isSequence = 0;";
      }

      schemaVersion = 6;
      *m_Dbs[p_ProfileId] << "UPDATE version "
        "SET schema = ?;" << schemaVersion;
    }

    if (schemaVersion == 6)
    {
      LOG_INFO("update db schema 6 to 7");

      *m_Dbs[p_ProfileId] << "ALTER TABLE contacts2 ADD COLUMN "
        "isAlias INT DEFAULT 0;";

      schemaVersion = 7;
      *m_Dbs[p_ProfileId] << "UPDATE version "
        "SET schema = ?;" << schemaVersion;
    }

    if (schemaVersion == 7)
    {
      LOG_INFO("update db schema 7 to 8");

      *m_Dbs[p_ProfileId] << "CREATE TABLE IF NOT EXISTS groupmembers ("
        "chatId TEXT,"
        "memberId TEXT"
        ");";

      schemaVersion = 8;
      *m_Dbs[p_ProfileId] << "UPDATE version "
        "SET schema = ?;" << schemaVersion;
    }

    if (schemaVersion == 8)
    {
      LOG_INFO("update db schema 8 to 9");

      *m_Dbs[p_ProfileId] << "ALTER TABLE chats2 ADD COLUMN isArchived INT;";

      schemaVersion = 9;
      *m_Dbs[p_ProfileId] << "UPDATE version "
        "SET schema = ?;" << schemaVersion;
    }

    if (schemaVersion == 9)
    {
      LOG_INFO("update db schema 9 to 10");

      *m_Dbs[p_ProfileId] << "ALTER TABLE messages ADD COLUMN isEdited INT DEFAULT 0;";

      schemaVersion = 10;
      *m_Dbs[p_ProfileId] << "UPDATE version "
        "SET schema = ?;" << schemaVersion;
    }

    if (schemaVersion == 10)
    {
      LOG_INFO("update db schema 10 to 11");

      *m_Dbs[p_ProfileId] << "ALTER TABLE messages ADD COLUMN isDeleted INT DEFAULT 0;";

      schemaVersion = 11;
      *m_Dbs[p_ProfileId] << "UPDATE version "
        "SET schema = ?;" << schemaVersion;
    }

    if (schemaVersion == 11)
    {
      LOG_INFO("update db schema 11 to 12");

      *m_Dbs[p_ProfileId] << "ALTER TABLE messages ADD COLUMN isPinned INT DEFAULT 0;";

      schemaVersion = 12;
      *m_Dbs[p_ProfileId] << "UPDATE version "
        "SET schema = ?;" << schemaVersion;
    }

    static const int64_t s_SchemaVersion = 12;
    if (schemaVersion > s_SchemaVersion)
    {
      LOG_WARNING("cache db schema %d from newer nchat version detected, if cache issues are encountered "
                  "please delete %s or perform a fresh nchat setup", schemaVersion, dbDir.c_str());
    }
    else
    {
      LOG_TRACE("db schema ready");
    }
  }
  catch (const sqlite::sqlite_exception& ex)
  {
    HANDLE_SQLITE_EXCEPTION(ex);
  }
}

void MessageCache::AddMessages(const std::string& p_ProfileId, const std::string& p_ChatId,
                               const std::string& p_FromMsgId,
                               const std::vector<ChatMessage>& p_ChatMessages)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<AddMessagesRequest> addMessagesRequest = std::make_shared<AddMessagesRequest>();
  addMessagesRequest->profileId = p_ProfileId;
  addMessagesRequest->chatId = p_ChatId;
  addMessagesRequest->fromMsgId = p_FromMsgId;
  addMessagesRequest->chatMessages = p_ChatMessages;
  EnqueueRequest(addMessagesRequest);
}

void MessageCache::UpdateMessages(const std::string& p_ProfileId, const std::string& p_ChatId,
                                  const std::vector<ChatMessage>& p_ChatMessages)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<AddMessagesRequest> addMessagesRequest = std::make_shared<AddMessagesRequest>();
  addMessagesRequest->profileId = p_ProfileId;
  addMessagesRequest->chatId = p_ChatId;
  addMessagesRequest->chatMessages = p_ChatMessages;
  addMessagesRequest->updateOnly = true;
  EnqueueRequest(addMessagesRequest);
}

void MessageCache::AddChats(const std::string& p_ProfileId, const std::vector<ChatInfo>& p_ChatInfos)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<AddChatsRequest> addChatsRequest = std::make_shared<AddChatsRequest>();
  addChatsRequest->profileId = p_ProfileId;
  addChatsRequest->chatInfos = p_ChatInfos;
  EnqueueRequest(addChatsRequest);
}

void MessageCache::AddContacts(const std::string& p_ProfileId, bool p_FullSync,
                               const std::vector<ContactInfo>& p_ContactInfos)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<AddContactsRequest> addContactsRequest = std::make_shared<AddContactsRequest>();
  addContactsRequest->profileId = p_ProfileId;
  addContactsRequest->fullSync = p_FullSync;
  addContactsRequest->contactInfos = p_ContactInfos;
  EnqueueRequest(addContactsRequest);
}

bool MessageCache::FetchChats(const std::string& p_ProfileId, const std::unordered_set<std::string>& p_ChatIds)
{
  if (!m_CacheEnabled) return false;

  std::unique_lock<std::mutex> lock(m_DbMutex);
  if (!m_Dbs[p_ProfileId]) return false;

  lock.unlock();

  std::shared_ptr<FetchChatsRequest> fetchChatsRequest = std::make_shared<FetchChatsRequest>();
  fetchChatsRequest->profileId = p_ProfileId;
  fetchChatsRequest->chatIds = p_ChatIds;

  LOG_DEBUG("cache sync fetch chats");
  PerformRequest(fetchChatsRequest);
  return true;
}

bool MessageCache::FetchContacts(const std::string& p_ProfileId)
{
  if (!m_CacheEnabled) return false;

  std::unique_lock<std::mutex> lock(m_DbMutex);
  if (!m_Dbs[p_ProfileId]) return false;

  lock.unlock();

  std::shared_ptr<FetchContactsRequest> fetchContactsRequest =
    std::make_shared<FetchContactsRequest>();
  fetchContactsRequest->profileId = p_ProfileId;

  LOG_DEBUG("cache sync fetch contacts");
  PerformRequest(fetchContactsRequest);
  return true;
}

bool MessageCache::FetchMessagesFrom(const std::string& p_ProfileId, const std::string& p_ChatId,
                                     const std::string& p_FromMsgId, const int p_Limit,
                                     const bool p_Sync)
{
  if (!m_CacheEnabled) return false;

  std::unique_lock<std::mutex> lock(m_DbMutex);
  if (!m_Dbs[p_ProfileId]) return false;

  if (m_CheckSequence[p_ProfileId] && !m_UpdatedSequence[p_ProfileId][p_ChatId]) return false;

  int count = 0;
  int64_t fromMsgIdTimeSent = std::numeric_limits<int64_t>::max();

  try
  {
    if (!p_FromMsgId.empty())
    {
      // *INDENT-OFF*
      *m_Dbs[p_ProfileId] << "SELECT timeSent FROM " + s_TableMessages + " WHERE chatId = ? AND id = ?;"
                          << p_ChatId << p_FromMsgId >>
        [&](const int64_t& timeSent)
        {
          fromMsgIdTimeSent = timeSent;
        };
      // *INDENT-ON*

      // A from message not (yet) cached has no known position relative to cached messages.
      if (m_CheckSequence[p_ProfileId] && (fromMsgIdTimeSent == std::numeric_limits<int64_t>::max()))
      {
        return false;
      }
    }

    if (m_CheckSequence[p_ProfileId])
    {
      // Get count of messages older than fromMsgIdTimeSent and newer than first message with isSequence = 0.
      // Thus forcing fetching of that message from server.
      // *INDENT-OFF*
      *m_Dbs[p_ProfileId] << "SELECT COUNT(*) FROM " + s_TableMessages + " WHERE chatId = ? AND timeSent < ? "
                             "AND timeSent > COALESCE((SELECT timeSent FROM messages WHERE chatId = ? "
                             "AND isSequence = 0 AND timeSent < ? ORDER BY timeSent DESC LIMIT 1), 0)"
                          << p_ChatId << fromMsgIdTimeSent << p_ChatId << fromMsgIdTimeSent >>
        [&](const int& countRes)
        {
          count = countRes;
        };
      // *INDENT-ON*
    }
    else
    {
      // *INDENT-OFF*
      *m_Dbs[p_ProfileId] << "SELECT COUNT(*) FROM " + s_TableMessages + " WHERE chatId = ? AND timeSent < ?;"
                          << p_ChatId << fromMsgIdTimeSent >>
        [&](const int& countRes)
        {
          count = countRes;
        };
      // *INDENT-ON*
    }
  }
  catch (const sqlite::sqlite_exception& ex)
  {
    HANDLE_SQLITE_EXCEPTION(ex);
  }

  lock.unlock();

  if (count > 0)
  {
    std::shared_ptr<FetchMessagesFromRequest> fetchFromRequest =
      std::make_shared<FetchMessagesFromRequest>();
    fetchFromRequest->profileId = p_ProfileId;
    fetchFromRequest->chatId = p_ChatId;
    fetchFromRequest->fromMsgId = p_FromMsgId;
    fetchFromRequest->fromMsgIdTimeSent = fromMsgIdTimeSent;
    fetchFromRequest->limit = std::min(p_Limit, count);

    if (p_Sync)
    {
      LOG_DEBUG("cache sync fetch %s from %s count %d limit %d", p_ChatId.c_str(),
                p_FromMsgId.c_str(), count, p_Limit);
      PerformRequest(fetchFromRequest);
    }
    else
    {
      LOG_DEBUG("cache async fetch %s from %s count %d limit %d", p_ChatId.c_str(),
                p_FromMsgId.c_str(), count, p_Limit);
      EnqueueRequest(fetchFromRequest);
    }

    return true;
  }
  else
  {
    LOG_DEBUG("cache cannot fetch %s from %s count %d limit %d", p_ChatId.c_str(),
              p_FromMsgId.c_str(), count, p_Limit);
    return false;
  }
}

bool MessageCache::FetchOneMessage(const std::string& p_ProfileId, const std::string& p_ChatId,
                                   const std::string& p_MsgId, const bool p_Sync)
{
  if (!m_CacheEnabled) return false;

  std::unique_lock<std::mutex> lock(m_DbMutex);
  if (!m_Dbs[p_ProfileId]) return false;

  LOG_TRACE("get cached message %s in %s", p_MsgId.c_str(), p_ChatId.c_str());

  int count = 0;
  try
  {
    // *INDENT-OFF*
    *m_Dbs[p_ProfileId] << "SELECT COUNT(*) FROM " + s_TableMessages + " WHERE chatId = ? AND id = ?;"
                        << p_ChatId << p_MsgId >>
      [&](const int& countRes)
      {
        count = countRes;
      };
    // *INDENT-ON*
  }
  catch (const sqlite::sqlite_exception& ex)
  {
    HANDLE_SQLITE_EXCEPTION(ex);
  }

  lock.unlock();

  if (count > 0)
  {
    std::shared_ptr<FetchOneMessageRequest> fetchOneRequest =
      std::make_shared<FetchOneMessageRequest>();
    fetchOneRequest->profileId = p_ProfileId;
    fetchOneRequest->chatId = p_ChatId;
    fetchOneRequest->msgId = p_MsgId;

    if (p_Sync)
    {
      LOG_DEBUG("cache sync fetch one %s %s", p_ChatId.c_str(), p_MsgId.c_str());
      PerformRequest(fetchOneRequest);
    }
    else
    {
      LOG_DEBUG("cache async fetch one %s %s", p_ChatId.c_str(), p_MsgId.c_str());
      EnqueueRequest(fetchOneRequest);
    }

    return true;
  }
  else
  {
    return false;
  }
}

bool MessageCache::GetOneMessage(const std::string& p_ProfileId, const std::string& p_ChatId,
                                 const std::string& p_MsgId, std::vector<ChatMessage>& p_ChatMessages)
{
  if (!m_CacheEnabled) return false;

  std::unique_lock<std::mutex> lock(m_DbMutex);
  if (!m_Dbs[p_ProfileId]) return false;

  PerformFetchOneMessage(p_ProfileId, p_ChatId, p_MsgId, p_ChatMessages);
  return !p_ChatMessages.empty();
}

void MessageCache::FindMessage(const std::string& p_ProfileId, const std::string& p_ChatId,
                               const std::string& p_FromMsgId, const std::string& p_LastMsgId,
                               const std::string& p_FindText, const std::string& p_FindMsgId,
                               bool p_FindPinned)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<FindCachedMessageRequest> findCachedMessageRequest =
    std::make_shared<FindCachedMessageRequest>();
  findCachedMessageRequest->profileId = p_ProfileId;
  findCachedMessageRequest->chatId = p_ChatId;
  findCachedMessageRequest->fromMsgId = p_FromMsgId;
  findCachedMessageRequest->lastMsgId = p_LastMsgId;
  findCachedMessageRequest->findText = p_FindText;
  findCachedMessageRequest->findMsgId = p_FindMsgId;
  findCachedMessageRequest->findPinned = p_FindPinned;
  EnqueueRequest(findCachedMessageRequest);
}

void MessageCache::DeleteOneMessage(const std::string& p_ProfileId, const std::string& p_ChatId,
                                    const std::string& p_MsgId)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<DeleteOneMessageRequest> deleteOneMessageRequest =
    std::make_shared<DeleteOneMessageRequest>();
  deleteOneMessageRequest->profileId = p_ProfileId;
  deleteOneMessageRequest->chatId = p_ChatId;
  deleteOneMessageRequest->msgId = p_MsgId;
  EnqueueRequest(deleteOneMessageRequest);
}

void MessageCache::DeleteChat(const std::string& p_ProfileId, const std::string& p_ChatId)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<DeleteOneChatRequest> deleteChatRequest =
    std::make_shared<DeleteOneChatRequest>();
  deleteChatRequest->profileId = p_ProfileId;
  deleteChatRequest->chatId = p_ChatId;
  EnqueueRequest(deleteChatRequest);
}

void MessageCache::DeleteContact(const std::string& p_ProfileId, const std::string& p_ContactId)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<DeleteOneContactRequest> deleteContactRequest =
    std::make_shared<DeleteOneContactRequest>();
  deleteContactRequest->profileId = p_ProfileId;
  deleteContactRequest->contactId = p_ContactId;
  EnqueueRequest(deleteContactRequest);
}

void MessageCache::MoveChat(const std::string& p_ProfileId, const std::string& p_ChatId,
                            const std::string& p_NewChatId)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<MoveChatRequest> moveChatRequest = std::make_shared<MoveChatRequest>();
  moveChatRequest->profileId = p_ProfileId;
  moveChatRequest->chatId = p_ChatId;
  moveChatRequest->newChatId = p_NewChatId;
  EnqueueRequest(moveChatRequest);
}

void MessageCache::UpdateMessageIsPinned(const std::string& p_ProfileId, const std::string& p_ChatId,
                                         const std::string& p_MsgId, bool p_IsPinned)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<UpdateMessageIsPinnedRequest> updateIsPinnedRequest =
    std::make_shared<UpdateMessageIsPinnedRequest>();
  updateIsPinnedRequest->profileId = p_ProfileId;
  updateIsPinnedRequest->chatId = p_ChatId;
  updateIsPinnedRequest->msgId = p_MsgId;
  updateIsPinnedRequest->isPinned = p_IsPinned;
  EnqueueRequest(updateIsPinnedRequest);
}

void MessageCache::UpdateMessageIsRead(const std::string& p_ProfileId, const std::string& p_ChatId,
                                       const std::string& p_MsgId, bool p_IsRead)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<UpdateMessageIsReadRequest> updateIsReadRequest = std::make_shared<UpdateMessageIsReadRequest>();
  updateIsReadRequest->profileId = p_ProfileId;
  updateIsReadRequest->chatId = p_ChatId;
  updateIsReadRequest->msgId = p_MsgId;
  updateIsReadRequest->isRead = p_IsRead;
  EnqueueRequest(updateIsReadRequest);
}

void MessageCache::UpdateMessageFileInfo(const std::string& p_ProfileId, const std::string& p_ChatId,
                                         const std::string& p_MsgId, const std::string& p_FileInfo)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<UpdateMessageFileInfoRequest> updateMessageFileInfoRequest =
    std::make_shared<UpdateMessageFileInfoRequest>();
  updateMessageFileInfoRequest->profileId = p_ProfileId;
  updateMessageFileInfoRequest->chatId = p_ChatId;
  updateMessageFileInfoRequest->msgId = p_MsgId;
  updateMessageFileInfoRequest->fileInfo = p_FileInfo;
  EnqueueRequest(updateMessageFileInfoRequest);
}

void MessageCache::UpdateMessageReactions(const std::string& p_ProfileId, const std::string& p_ChatId,
                                          const std::string& p_MsgId, const Reactions& p_Reactions)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<UpdateMessageReactionsRequest> updateMessageReactionsRequest =
    std::make_shared<UpdateMessageReactionsRequest>();
  updateMessageReactionsRequest->profileId = p_ProfileId;
  updateMessageReactionsRequest->chatId = p_ChatId;
  updateMessageReactionsRequest->msgId = p_MsgId;
  updateMessageReactionsRequest->reactions = p_Reactions;
  EnqueueRequest(updateMessageReactionsRequest);
}

void MessageCache::UpdateMute(const std::string& p_ProfileId, const std::string& p_ChatId, bool p_IsMuted)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<UpdateMuteRequest> updateMuteRequest =
    std::make_shared<UpdateMuteRequest>();
  updateMuteRequest->profileId = p_ProfileId;
  updateMuteRequest->chatId = p_ChatId;
  updateMuteRequest->isMuted = p_IsMuted;
  EnqueueRequest(updateMuteRequest);
}

void MessageCache::UpdateArchived(const std::string& p_ProfileId, const std::string& p_ChatId, bool p_IsArchived)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<UpdateArchivedRequest> updateArchivedRequest =
    std::make_shared<UpdateArchivedRequest>();
  updateArchivedRequest->profileId = p_ProfileId;
  updateArchivedRequest->chatId = p_ChatId;
  updateArchivedRequest->isArchived = p_IsArchived;
  EnqueueRequest(updateArchivedRequest);
}

void MessageCache::ResetSequence(const std::string& p_ProfileId, const std::string& p_ChatId)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<ResetSequenceRequest> resetSequenceRequest =
    std::make_shared<ResetSequenceRequest>();
  resetSequenceRequest->profileId = p_ProfileId;
  resetSequenceRequest->chatId = p_ChatId;
  EnqueueRequest(resetSequenceRequest);
}

void MessageCache::UpdatePin(const std::string& p_ProfileId, const std::string& p_ChatId, bool p_IsPinned,
                             int64_t p_TimePinned)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<UpdatePinRequest> updatePinRequest =
    std::make_shared<UpdatePinRequest>();
  updatePinRequest->profileId = p_ProfileId;
  updatePinRequest->chatId = p_ChatId;
  updatePinRequest->isPinned = p_IsPinned;
  updatePinRequest->timePinned = p_TimePinned;
  EnqueueRequest(updatePinRequest);
}

void MessageCache::AddGroupMembers(const std::string& p_ProfileId, const std::string& p_ChatId,
                                   const std::vector<std::string>& p_MemberIds)
{
  if (!m_CacheEnabled) return;

  std::shared_ptr<AddGroupMembersRequest> addGroupMembersRequest =
    std::make_shared<AddGroupMembersRequest>();
  addGroupMembersRequest->profileId = p_ProfileId;
  addGroupMembersRequest->chatId = p_ChatId;
  addGroupMembersRequest->memberIds = p_MemberIds;
  EnqueueRequest(addGroupMembersRequest);
}

void MessageCache::FetchGroupMembers(const std::string& p_ProfileId, const std::string& p_ChatId)
{
  LOG_INFO("FetchGroupMembers()");
  if (!m_CacheEnabled) return;

  std::shared_ptr<FetchGroupMembersRequest> fetchGroupMembersRequest =
    std::make_shared<FetchGroupMembersRequest>();
  fetchGroupMembersRequest->profileId = p_ProfileId;
  fetchGroupMembersRequest->chatId = p_ChatId;
  EnqueueRequest(fetchGroupMembersRequest);
}

std::vector<ContactInfo> MessageCache::FetchGroupMembersSync(const std::string& p_ProfileId,
                                                             const std::string& p_ChatId)
{
  std::vector<ContactInfo> contactInfos;
  if (!m_CacheEnabled) return contactInfos;

  std::unique_lock<std::mutex> lock(m_DbMutex);
  if (!m_Dbs[p_ProfileId]) return contactInfos;

  try
  {
    // *INDENT-OFF*
    *m_Dbs[p_ProfileId] <<
      "SELECT g.memberId, COALESCE(c.name, ''), COALESCE(c.phone, ''), COALESCE(c.isSelf, 0) "
      "FROM groupmembers g LEFT JOIN " + s_TableContacts + " c ON g.memberId = c.id "
      "WHERE g.chatId = ?;" << p_ChatId >>
      [&](const std::string& memberId, const std::string& name, const std::string& phone, int32_t isSelf)
      {
        ContactInfo ci;
        ci.id = memberId;
        ci.name = name;
        ci.phone = phone;
        ci.isSelf = isSelf;
        contactInfos.push_back(ci);
      };
    // *INDENT-ON*
  }
  catch (const sqlite::sqlite_exception& ex)
  {
    HANDLE_SQLITE_EXCEPTION(ex);
  }

  return contactInfos;
}

std::vector<std::string> MessageCache::GetChatIdsSync(const std::string& p_ProfileId)
{
  std::vector<std::string> chatIds;
  if (!m_CacheEnabled) return chatIds;

  std::unique_lock<std::mutex> lock(m_DbMutex);
  if (!m_Dbs[p_ProfileId]) return chatIds;

  try
  {
    // *INDENT-OFF*
    *m_Dbs[p_ProfileId] << "SELECT DISTINCT chatId FROM " + s_TableMessages + ";" >>
      [&](const std::string& chatId)
      {
        chatIds.push_back(chatId);
      };
    // *INDENT-ON*
  }
  catch (const sqlite::sqlite_exception& ex)
  {
    HANDLE_SQLITE_EXCEPTION(ex);
  }

  return chatIds;
}

void MessageCache::Export(const std::string& p_ExportDir)
{
  if (!m_CacheEnabled)
  {
    std::cout << "Export failed (cache not enabled).\n";
    LOG_ERROR("export failed, cache not enabled.");
    return;
  }

  std::unique_lock<std::mutex> lock(m_DbMutex);

  for (auto& db : m_Dbs)
  {
    const std::string profileId = db.first;
    const std::string dirPath = p_ExportDir + "/" + profileId;
    FileUtil::RmDir(dirPath);
    FileUtil::MkDir(dirPath);

    std::cout << profileId << "\n";

    std::vector<std::string> chatIds;
    std::map<std::string, std::string> contactNames;

    try
    {
      // *INDENT-OFF*
      *m_Dbs[profileId] << "SELECT DISTINCT chatId FROM messages;" >>
        [&](const std::string& chatId)
        {
          chatIds.push_back(chatId);
        };

      const std::string selfName = "You";
      *m_Dbs[profileId] << "SELECT id, name, isSelf FROM " + s_TableContacts + ";" >>
        [&](const std::string& id, const std::string& name, int32_t isSelf)
        {
          contactNames[id] = isSelf ? selfName : name;
        };
      // *INDENT-ON*
    }
    catch (const sqlite::sqlite_exception& ex)
    {
      HANDLE_SQLITE_EXCEPTION(ex);
    }

    const int limit = std::numeric_limits<int>::max();
    const int64_t fromMsgIdTimeSent = std::numeric_limits<int64_t>::max();
    for (const auto& chatId : chatIds)
    {
      std::ofstream outFile;
      std::string lastYear;
      std::string chatName = chatId;
      std::string chatUser = contactNames[chatId];
      if (!chatUser.empty())
      {
        chatUser.erase(remove_if(chatUser.begin(), chatUser.end(), [](char c) { return !isalpha(c); }), chatUser.end());
        chatName += "_" + chatUser;
      }

      std::vector<ChatMessage> chatMessages;
      PerformFetchMessagesFrom(profileId, chatId, fromMsgIdTimeSent, limit, chatMessages);

      std::map<std::string, std::string> messageMap;
      for (auto chatMessage = chatMessages.rbegin(); chatMessage != chatMessages.rend(); ++chatMessage)
      {
        std::string timestr = TimeUtil::GetTimeString(chatMessage->timeSent, true /* p_IsExport */);
        std::string year = TimeUtil::GetYearString(chatMessage->timeSent);;
        if (year != lastYear)
        {
          lastYear = year;
          std::string outPath = dirPath + "/" + chatName + "_" + year + ".txt";
          std::cout << "Writing " << outPath << "\n";
          if (outFile.is_open())
          {
            outFile.close();
          }

          outFile.open(outPath, std::ios::binary);
        }

        std::string sender =
          contactNames[chatMessage->senderId].empty() ? chatMessage->senderId : contactNames[chatMessage->senderId];
        std::string header = sender + " (" + timestr + ")";
        outFile << header << "\n";

        std::string quotedMsg;
        messageMap[chatMessage->id] = chatMessage->text;
        if (!chatMessage->quotedId.empty())
        {
          auto quotedIt = messageMap.find(chatMessage->quotedId);
          if (quotedIt != messageMap.end())
          {
            quotedMsg = "> " + quotedIt->second;
            quotedMsg =
              StrUtil::ToString(StrUtil::Join(StrUtil::WordWrap(StrUtil::ToWString(quotedMsg),
                                                                72, false, false, true, 2), L"\n"));
          }
          else
          {
            quotedMsg = ">";
          }

          outFile << quotedMsg << "\n";
        }

        if (!chatMessage->fileInfo.empty())
        {
          FileInfo fileInfo = ProtocolUtil::FileInfoFromHex(chatMessage->fileInfo);
          std::string fileName = FileUtil::BaseName(fileInfo.filePath);
          outFile << fileName << "\n";
        }

        if (!chatMessage->text.empty())
        {
          outFile << chatMessage->text << "\n";
        }

        outFile << "\n";
      }
    }
  }

  std::cout << "Export completed.\n";
}

void MessageCache::Process()
{
  while (m_Running)
  {
    std::shared_ptr<Request> request;

    {
      std::unique_lock<std::mutex> lock(m_QueueMutex);
      while (m_Queue.empty() && m_Running)
      {
        m_CondVar.wait(lock);
      }

      if (!m_Running)
      {
        break;
      }

      request = m_Queue.front();
      m_Queue.pop_front();
    }

    PerformRequest(request);
    std::this_thread::yield(); // hack for GCC -O2 to enable context switching
  }

  ProcessRemaining();
}

void MessageCache::ProcessRemaining()
{
  // Perform remaining write requests on exit, so already received updates are not lost. Read
  // requests are skipped, as their results have no receiver after ui and protocol cleanup.
  auto isReadRequest = [](RequestType p_RequestType)
  {
    switch (p_RequestType)
    {
      case FetchChatsRequestType:
      case FetchContactsRequestType:
      case FetchMessagesFromRequestType:
      case FetchOneMessageRequestType:
      case FindCachedMessageRequestType:
      case FetchGroupMembersRequestType:
        return true;

      default:
        return false;
    }
  };

  static const int64_t timeoutMs = 5000;
  static const int64_t notifyMs = 500;
  const int64_t startTimeMs = TimeUtil::GetCurrentTimeMSec();
  bool isNotified = false;
  int performed = 0;
  int skipped = 0;
  int remaining = 0;

  while (true)
  {
    const int64_t elapsedMs = TimeUtil::GetCurrentTimeMSec() - startTimeMs;
    std::shared_ptr<Request> request;

    {
      std::unique_lock<std::mutex> lock(m_QueueMutex);
      if (m_Queue.empty()) break;

      if (elapsedMs >= timeoutMs)
      {
        remaining = static_cast<int>(m_Queue.size());
        break;
      }

      request = m_Queue.front();
      m_Queue.pop_front();
    }

    if (isReadRequest(request->GetRequestType()))
    {
      ++skipped;
      continue;
    }

    if (!isNotified && (elapsedMs >= notifyMs))
    {
      isNotified = true;
      std::cout << "Syncing messages to cache (ctrl-c to abort)" << std::endl;
    }

    PerformRequest(request);
    ++performed;
  }

  const int64_t elapsedMs = TimeUtil::GetCurrentTimeMSec() - startTimeMs;
  // w = writes performed, r = reads skipped, left = requests dropped on timeout
  static const int64_t logInfoMs = 10;
  if (remaining > 0)
  {
    LOG_WARNING("cache exit %lld ms w%d r%d left %d", elapsedMs, performed, skipped, remaining);
  }
  else if ((performed > 0) || (skipped > 0) || (elapsedMs >= logInfoMs))
  {
    LOG_INFO("cache exit %lld ms w%d r%d", elapsedMs, performed, skipped);
  }
  else
  {
    LOG_DEBUG("cache exit %lld ms w%d r%d", elapsedMs, performed, skipped);
  }
}

void MessageCache::EnqueueRequest(std::shared_ptr<Request> p_Request)
{
  std::unique_lock<std::mutex> lock(m_QueueMutex);
  m_Queue.push_back(p_Request);
  m_CondVar.notify_one();
}

void MessageCache::PerformRequest(std::shared_ptr<Request> p_Request)
{
  switch (p_Request->GetRequestType())
  {
    case AddMessagesRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<AddMessagesRequest> addMessagesRequest =
          std::static_pointer_cast<AddMessagesRequest>(p_Request);
        const std::string& profileId = addMessagesRequest->profileId;
        if (!m_Dbs[profileId]) return;

        if (addMessagesRequest->chatMessages.empty()) return;

        const std::string& chatId = addMessagesRequest->chatId;
        const std::string& fromMsgId = addMessagesRequest->fromMsgId;
        const bool updateOnly = addMessagesRequest->updateOnly;
        LOG_DEBUG("cache %s %s %s %d", (updateOnly ? "update" : "add"), chatId.c_str(), fromMsgId.c_str(),
                  addMessagesRequest->chatMessages.size());

        if (m_CheckSequence[profileId] && !updateOnly)
        {
          if (!m_UpdatedSequence[profileId][chatId])
          {
            m_UpdatedSequence[profileId][chatId] = true;

            std::map<int64_t, std::string> timeSentMsgId;
            for (const auto& msg : addMessagesRequest->chatMessages)
            {
              timeSentMsgId[msg.timeSent] = msg.id;
            }

            auto oldestMsg = timeSentMsgId.begin();
            const int64_t oldestTimeSent = oldestMsg->first;
            const std::string oldestMsgId = oldestMsg->second;

            int count = 0;
            try
            {
              // *INDENT-OFF*
              *m_Dbs[profileId] << "SELECT COUNT(*) FROM " + s_TableMessages + " WHERE chatId = ? AND id = ?;"
                                << chatId << oldestMsgId >>
                [&](const int& countRes)
                {
                  count = countRes;
                };
              // *INDENT-ON*
            }
            catch (const sqlite::sqlite_exception& ex)
            {
              HANDLE_SQLITE_EXCEPTION(ex);
            }

            if (count > 0)
            {
              LOG_DEBUG("cache in sequence %s", chatId.c_str());
            }
            else
            {
              LOG_DEBUG("cache clear sequence %s before %lld", chatId.c_str(), oldestTimeSent);
              try
              {
                // When adding new messages to cache and there is a gap until existing cached messages
                // set isSequence = 0 for the newest existing cached message, indicating that messages
                // must be fetched from server up until that point.
                // Once fetched from server isSequence will be overwritted during INSERT INTO with default
                // value of 1.
                // *INDENT-OFF*
                *m_Dbs[profileId] << "UPDATE " + s_TableMessages + " SET isSequence = 0 "
                                     "WHERE chatId = ? AND id = "
                                     "(SELECT id FROM " + s_TableMessages + " "
                                     " WHERE chatId = ? AND timeSent < ? ORDER BY timeSent DESC LIMIT 1)"
                                  << chatId << chatId << oldestTimeSent;
                // *INDENT-ON*
              }
              catch (const sqlite::sqlite_exception& ex)
              {
                HANDLE_SQLITE_EXCEPTION(ex);
              }
            }
          }
        }

        // Insert (replace) message, or for update only, update an already cached message. Update only
        // keeps isSequence (gap marker) and never inserts, as an out-of-sequence message would
        // otherwise falsely indicate contiguous history.
        auto writeMessage = [&](const ChatMessage& p_Msg, const std::vector<char>& p_ReactionsBytes)
        {
          try
          {
            if (updateOnly)
            {
              *m_Dbs[profileId] << "UPDATE " + s_TableMessages + " SET "
                "senderId = ?, text = ?, quotedId = ?, quotedText = ?, quotedSender = ?, fileInfo = ?, timeSent = ?, "
                "isOutgoing = ?, isRead = ?, isEdited = ?, isDeleted = ?, isPinned = ?, reactions = ? "
                "WHERE chatId = ? AND id = ?;" <<
                p_Msg.senderId << p_Msg.text << p_Msg.quotedId << p_Msg.quotedText << p_Msg.quotedSender <<
                p_Msg.fileInfo << p_Msg.timeSent << p_Msg.isOutgoing << p_Msg.isRead << p_Msg.isEdited <<
                p_Msg.isDeleted << p_Msg.isPinned << p_ReactionsBytes << chatId << p_Msg.id;
            }
            else
            {
              *m_Dbs[profileId] << "INSERT INTO " + s_TableMessages + " "
                "(chatId, id, senderId, text, quotedId, quotedText, quotedSender, fileInfo, timeSent, isOutgoing, isRead, isEdited, isDeleted, isPinned, reactions) VALUES "
                "(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?);" <<
                chatId << p_Msg.id << p_Msg.senderId << p_Msg.text << p_Msg.quotedId << p_Msg.quotedText << p_Msg.quotedSender <<
                p_Msg.fileInfo << p_Msg.timeSent << p_Msg.isOutgoing << p_Msg.isRead << p_Msg.isEdited << p_Msg.isDeleted << p_Msg.isPinned << p_ReactionsBytes;
            }
          }
          catch (const sqlite::sqlite_exception& ex)
          {
            HANDLE_SQLITE_EXCEPTION(ex);
          }
        };

        std::vector<std::shared_ptr<NewMessageReactionsNotify>> reactionsNotifies;
        for (const auto& msg : addMessagesRequest->chatMessages)
        {
          // Fetch already cached message reactions
          bool isCached = false;
          Reactions oldReactions;
          try
          {
            // *INDENT-OFF*
            *m_Dbs[profileId] << "SELECT reactions FROM " + s_TableMessages + " WHERE chatId = ? AND id = ?;" <<
              chatId << msg.id >>
              [&](const std::vector<char>& reactionsBytes)
              {
                isCached = true;
                if (!reactionsBytes.empty())
                {
                  oldReactions = Serialization::FromBytes<Reactions>(reactionsBytes);
                }
              };
            // *INDENT-ON*
          }
          catch (const sqlite::sqlite_exception& ex)
          {
            HANDLE_SQLITE_EXCEPTION(ex);
          }

          if (updateOnly && !isCached) continue;

          Reactions reactions = msg.reactions;
          if (CacheUtil::IsDefaultReactions(oldReactions))
          {
            // If not previously cached, or cached reactions are default, then overwrite.

            LOG_DEBUG("insert reactions %s", msg.id.c_str());

            std::vector<char> reactionsBytes;
            if (!CacheUtil::IsDefaultReactions(reactions))
            {
              reactionsBytes = Serialization::ToBytes(reactions);
            }

            writeMessage(msg, reactionsBytes);
          }
          else
          {
            // If message already exists and has non-default reactions, then merge reactions.

            LOG_DEBUG("merge reactions %s", msg.id.c_str());
            CacheUtil::UpdateReactions(oldReactions, reactions);
            std::vector<char> reactionsBytes;
            if (!CacheUtil::IsDefaultReactions(reactions))
            {
              reactionsBytes = Serialization::ToBytes(reactions);
            }

            writeMessage(msg, reactionsBytes);

            {
              // Consolidated info to send to ui
              std::shared_ptr<NewMessageReactionsNotify> newMessageReactionsNotify =
                std::make_shared<NewMessageReactionsNotify>(profileId);
              newMessageReactionsNotify->chatId = chatId;
              newMessageReactionsNotify->msgId = msg.id;
              newMessageReactionsNotify->reactions = reactions;
              reactionsNotifies.push_back(newMessageReactionsNotify);
            }
          }
        }

        // Call message handler without holding db mutex, as the handler may acquire other locks
        lock.unlock();
        for (const auto& reactionsNotify : reactionsNotifies)
        {
          CallMessageHandler(reactionsNotify);
        }
      }
      break;

    case AddChatsRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<AddChatsRequest> addChatsRequest =
          std::static_pointer_cast<AddChatsRequest>(p_Request);
        const std::string& profileId = addChatsRequest->profileId;
        if (!m_Dbs[profileId]) return;

        LOG_DEBUG("cache add chats %d", addChatsRequest->chatInfos.size());

        if (addChatsRequest->chatInfos.empty()) return;

        try
        {
          *m_Dbs[profileId] << "BEGIN;";
          for (const auto& chatInfo : addChatsRequest->chatInfos)
          {
            *m_Dbs[profileId] << "INSERT INTO " + s_TableChats + " "
              "(id, isMuted, isPinned, lastMessageTime, isArchived) VALUES "
              "(?, ?, ?, ?, ?);" <<
              chatInfo.id << chatInfo.isMuted << chatInfo.isPinned <<
              chatInfo.lastMessageTime << chatInfo.isArchived;
          }
          *m_Dbs[profileId] << "COMMIT;";
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
          RollbackTransaction(*m_Dbs[profileId]);
        }
      }
      break;

    case AddContactsRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<AddContactsRequest> addContactsRequest =
          std::static_pointer_cast<AddContactsRequest>(p_Request);
        const bool fullSync = addContactsRequest->fullSync;
        const std::string& profileId = addContactsRequest->profileId;
        if (!m_Dbs[profileId]) return;

        LOG_DEBUG("cache add contacts %d", addContactsRequest->contactInfos.size());

        if (addContactsRequest->contactInfos.empty()) return;

        try
        {
          *m_Dbs[profileId] << "BEGIN;";
          if (fullSync)
          {
            *m_Dbs[profileId] << "DELETE FROM " + s_TableContacts + ";";
          }

          for (const auto& contactInfo : addContactsRequest->contactInfos)
          {
            *m_Dbs[profileId] << "INSERT INTO " + s_TableContacts + " "
              "(id, name, phone, isSelf, isAlias) VALUES "
              "(?,?,?,?,?);" <<
              contactInfo.id << contactInfo.name << contactInfo.phone << contactInfo.isSelf <<
              contactInfo.isAlias;
          }
          *m_Dbs[profileId] << "COMMIT;";
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
          RollbackTransaction(*m_Dbs[profileId]);
        }
      }
      break;

    case FetchChatsRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<FetchChatsRequest> fetchChatsRequest =
          std::static_pointer_cast<FetchChatsRequest>(p_Request);
        const std::string& profileId = fetchChatsRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const bool noFilter = fetchChatsRequest->chatIds.empty();
        std::vector<ChatInfo> chatInfos;
        try
        {
          // *INDENT-OFF*
          std::map<std::string, int32_t> chatIdMuted;
          std::map<std::string, int32_t> chatIdPinned;
          std::map<std::string, int64_t> chatIdLastMessageTime;
          std::map<std::string, int32_t> chatIdArchived;
          *m_Dbs[profileId] << "SELECT id, isMuted, isPinned, lastMessageTime, isArchived FROM " + s_TableChats + ";" >>
            [&](const std::string& chatId, int32_t isMuted, int32_t isPinned, int64_t lastMessageTime,
                int32_t isArchived)
            {
              chatIdMuted[chatId] = isMuted;
              chatIdPinned[chatId] = isPinned;
              chatIdLastMessageTime[chatId] = lastMessageTime;
              chatIdArchived[chatId] = isArchived;
            };

          *m_Dbs[profileId] << "SELECT chatId, MAX(timeSent), isOutgoing, isRead FROM " + s_TableMessages + " "
            "GROUP BY chatId;" >>
            [&](const std::string& chatId, int64_t timeSent, int32_t isOutgoing, int32_t isRead)
            {
              if (noFilter || fetchChatsRequest->chatIds.count(chatId))
              {
                ChatInfo chatInfo;
                chatInfo.id = chatId;
                chatInfo.isUnread = !isOutgoing && !isRead;
                chatInfo.isMuted = chatIdMuted[chatId];
                chatInfo.isPinned = chatIdPinned[chatId];
                chatInfo.isArchived = chatIdArchived[chatId];
                chatInfo.lastMessageTime = chatInfo.isPinned ? chatIdLastMessageTime[chatId] : timeSent;
                chatInfos.push_back(chatInfo);
              }
            };
          // *INDENT-ON*
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        lock.unlock();
        LOG_DEBUG("cache fetch %d chats", chatInfos.size());

        std::shared_ptr<NewChatsNotify> newChatsNotify =
          std::make_shared<NewChatsNotify>(profileId);
        newChatsNotify->success = true;
        newChatsNotify->chatInfos = chatInfos;
        CallMessageHandler(newChatsNotify);
      }
      break;

    case FetchContactsRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<FetchContactsRequest> fetchContactsRequest =
          std::static_pointer_cast<FetchContactsRequest>(p_Request);
        const std::string& profileId = fetchContactsRequest->profileId;
        if (!m_Dbs[profileId]) return;

        std::vector<ContactInfo> contactInfos;
        try
        {
          // *INDENT-OFF*
          *m_Dbs[profileId] << "SELECT id, name, phone, isSelf, isAlias FROM " + s_TableContacts + ";" >>
            [&](const std::string& id, const std::string& name, const std::string& phone, int32_t isSelf, int32_t isAlias)
            {
              ContactInfo contactInfo;
              contactInfo.id = id;
              contactInfo.name = name;
              contactInfo.phone = phone;
              contactInfo.isSelf = isSelf;
              contactInfo.isAlias = isAlias;
              contactInfos.push_back(contactInfo);
            };
          // *INDENT-ON*
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        lock.unlock();
        LOG_DEBUG("cache fetch %d contacts", contactInfos.size());

        std::shared_ptr<NewContactsNotify> newContactsNotify =
          std::make_shared<NewContactsNotify>(profileId);
        newContactsNotify->contactInfos = contactInfos;
        CallMessageHandler(newContactsNotify);
      }
      break;

    case FetchMessagesFromRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<FetchMessagesFromRequest> fetchFromRequest =
          std::static_pointer_cast<FetchMessagesFromRequest>(p_Request);
        const std::string& profileId = fetchFromRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = fetchFromRequest->chatId;
        const std::string& fromMsgId = fetchFromRequest->fromMsgId;
        const int64_t fromMsgIdTimeSent = fetchFromRequest->fromMsgIdTimeSent;
        const int limit = fetchFromRequest->limit;

        std::vector<ChatMessage> chatMessages;
        PerformFetchMessagesFrom(profileId, chatId, fromMsgIdTimeSent, limit, chatMessages);
        LOG_DEBUG("cache fetch from %s %s %d %d", chatId.c_str(), fromMsgId.c_str(), limit, chatMessages.size());
        lock.unlock();

        std::shared_ptr<NewMessagesNotify> newMessagesNotify = std::make_shared<NewMessagesNotify>(profileId);
        newMessagesNotify->success = true;
        newMessagesNotify->chatId = chatId;
        newMessagesNotify->chatMessages = chatMessages;
        newMessagesNotify->fromMsgId = fromMsgId;
        newMessagesNotify->cached = true;
        newMessagesNotify->sequence = true; // in-sequence history request
        CallMessageHandler(newMessagesNotify);
      }
      break;

    case FetchOneMessageRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<FetchOneMessageRequest> fetchOneRequest =
          std::static_pointer_cast<FetchOneMessageRequest>(p_Request);
        const std::string& profileId = fetchOneRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = fetchOneRequest->chatId;
        const std::string& msgId = fetchOneRequest->msgId;

        std::vector<ChatMessage> chatMessages;
        PerformFetchOneMessage(profileId, chatId, msgId, chatMessages);
        LOG_DEBUG("cache fetch one %s %s %d", chatId.c_str(), msgId.c_str(), chatMessages.size());
        lock.unlock();

        if (!chatMessages.empty())
        {
          std::shared_ptr<NewMessagesNotify> newMessagesNotify = std::make_shared<NewMessagesNotify>(profileId);
          newMessagesNotify->success = true;
          newMessagesNotify->chatId = chatId;
          newMessagesNotify->chatMessages = chatMessages;
          newMessagesNotify->cached = true;
          newMessagesNotify->sequence = false; // out-of-sequence single message
          CallMessageHandler(newMessagesNotify);
        }
      }
      break;

    case FindCachedMessageRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<FindCachedMessageRequest> findCachedMessageRequest =
          std::static_pointer_cast<FindCachedMessageRequest>(p_Request);
        const std::string& profileId = findCachedMessageRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = findCachedMessageRequest->chatId;
        const std::string& fromMsgId = findCachedMessageRequest->fromMsgId;
        const std::string& findText = findCachedMessageRequest->findText;
        const std::string& findMsgId = findCachedMessageRequest->findMsgId;
        const bool findPinned = findCachedMessageRequest->findPinned;

        int64_t findFromMsgIdTimeSent = 0;
        if (!fromMsgId.empty())
        {
          try
          {
            // *INDENT-OFF*
            *m_Dbs[profileId] << "SELECT timeSent FROM " + s_TableMessages + " WHERE chatId = ? AND id = ?;" <<
              chatId << fromMsgId >>
              [&](const int64_t& timeSent)
              {
                findFromMsgIdTimeSent = timeSent;
              };
            // *INDENT-ON*
          }
          catch (const sqlite::sqlite_exception& ex)
          {
            HANDLE_SQLITE_EXCEPTION(ex);
          }
        }
        else
        {
          findFromMsgIdTimeSent = std::numeric_limits<int64_t>::max();
        }

        std::string foundMsgId;
        int64_t foundMsgIdTimeSent = 0;
        if (!findText.empty())
        {
          try
          {
            // *INDENT-OFF*
            *m_Dbs[profileId] <<
              "SELECT " + s_TableMessages + ".id, timeSent "
              "FROM " + s_TableMessages + " "
              "LEFT JOIN " + s_TableContacts + " "
              "ON " + s_TableMessages + ".senderId = " + s_TableContacts + ".id "
              "WHERE chatId = ? AND timeSent < ? "
              "AND ((instr(ncfold(text), ncfold(?)) > 0) OR "
              "     (instr(ncfold(CASE WHEN isSelf THEN 'You' ELSE name END), ncfold(?)) > 0)) "
              "ORDER BY timeSent DESC LIMIT 1;"
              << chatId << findFromMsgIdTimeSent << findText << findText >>
              [&](const std::string& id, const int64_t& timeSent)
              {
                foundMsgId = id;
                foundMsgIdTimeSent = timeSent;
              };
            // *INDENT-ON*
          }
          catch (const sqlite::sqlite_exception& ex)
          {
            HANDLE_SQLITE_EXCEPTION(ex);
          }
        }
        else if (!findMsgId.empty())
        {
          try
          {
            // *INDENT-OFF*
            *m_Dbs[profileId] <<
              "SELECT id, timeSent FROM " + s_TableMessages + " WHERE chatId = ? AND id = ?;" << chatId << findMsgId >>
              [&](const std::string& id, const int64_t& timeSent)
              {
                foundMsgId = id;
                foundMsgIdTimeSent = timeSent;
              };
            // *INDENT-ON*
          }
          catch (const sqlite::sqlite_exception& ex)
          {
            HANDLE_SQLITE_EXCEPTION(ex);
          }
        }
        else if (findPinned)
        {
          try
          {
            // *INDENT-OFF*
            *m_Dbs[profileId] <<
              "SELECT id, timeSent FROM " + s_TableMessages + " WHERE chatId = ? AND timeSent < ? AND isPinned = 1 "
              "ORDER BY timeSent DESC LIMIT 1;" << chatId << findFromMsgIdTimeSent >>
              [&](const std::string& id, const int64_t& timeSent)
              {
                foundMsgId = id;
                foundMsgIdTimeSent = timeSent;
              };
            // *INDENT-ON*
          }
          catch (const sqlite::sqlite_exception& ex)
          {
            HANDLE_SQLITE_EXCEPTION(ex);
          }
        }
        else
        {
          LOG_WARNING("neither text nor msg id nor pinned specified");
        }

        if (!foundMsgId.empty())
        {
          int64_t fetchFromMsgIdTimeSent = 0;
          const std::string& lastMsgId = findCachedMessageRequest->lastMsgId;
          if (!lastMsgId.empty())
          {
            try
            {
              // *INDENT-OFF*
              *m_Dbs[profileId] << "SELECT timeSent FROM " + s_TableMessages + " WHERE chatId = ? AND id = ?;" <<
                chatId << lastMsgId >>
                [&](const int64_t& timeSent)
                {
                  fetchFromMsgIdTimeSent = timeSent;
                };
              // *INDENT-ON*
            }
            catch (const sqlite::sqlite_exception& ex)
            {
              HANDLE_SQLITE_EXCEPTION(ex);
            }
          }
          else
          {
            fetchFromMsgIdTimeSent = std::numeric_limits<int64_t>::max();
          }

          int limit = 0;
          if (fetchFromMsgIdTimeSent > foundMsgIdTimeSent)
          {
            // Determine number of messages to fetch
            try
            {
              // *INDENT-OFF*
              *m_Dbs[profileId] << "SELECT COUNT(id) FROM " + s_TableMessages + " WHERE chatId = ? AND timeSent < ? AND timeSent >= ?;" <<
                chatId << fetchFromMsgIdTimeSent << foundMsgIdTimeSent >>
                [&](const int64_t& count)
                {
                  limit = count;
                };
              // *INDENT-ON*
            }
            catch (const sqlite::sqlite_exception& ex)
            {
              HANDLE_SQLITE_EXCEPTION(ex);
            }
          }

          std::vector<ChatMessage> chatMessages;
          if (limit > 0)
          {
            // @todo: consider not fetching cache with "gaps" when isSequence = 0 is encountered.
            PerformFetchMessagesFrom(profileId, chatId, fetchFromMsgIdTimeSent, limit, chatMessages);
          }

          lock.unlock();

          if (!chatMessages.empty())
          {
            std::shared_ptr<NewMessagesNotify> newMessagesNotify = std::make_shared<NewMessagesNotify>(profileId);
            newMessagesNotify->success = true;
            newMessagesNotify->chatId = chatId;
            newMessagesNotify->chatMessages = chatMessages;
            newMessagesNotify->fromMsgId = lastMsgId;
            newMessagesNotify->cached = true;
            newMessagesNotify->sequence = true; // in-sequence history request
            CallMessageHandler(newMessagesNotify);
          }

          std::shared_ptr<FindMessageNotify> findMessageNotify = std::make_shared<FindMessageNotify>(profileId);
          findMessageNotify->success = true;
          findMessageNotify->chatId = chatId;
          findMessageNotify->msgId = foundMsgId;
          CallMessageHandler(findMessageNotify);
        }
        else
        {
          lock.unlock();

          std::shared_ptr<FindMessageNotify> findMessageNotify = std::make_shared<FindMessageNotify>(profileId);
          findMessageNotify->success = false;
          findMessageNotify->chatId = chatId;
          findMessageNotify->msgId = findMsgId;
          CallMessageHandler(findMessageNotify);
        }
      }
      break;

    case DeleteOneMessageRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<DeleteOneMessageRequest> deleteOneMessageRequest =
          std::static_pointer_cast<DeleteOneMessageRequest>(p_Request);
        const std::string& profileId = deleteOneMessageRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = deleteOneMessageRequest->chatId;
        const std::string& msgId = deleteOneMessageRequest->msgId;

        try
        {
          if (m_CheckSequence[profileId])
          {
            // When deleting a message with isSequence = 0, move the indication to the next older
            // cached message, to not lose track of messages needing to be fetched from server.
            *m_Dbs[profileId] << "UPDATE " + s_TableMessages + " SET isSequence = 0 "
              "WHERE chatId = ? AND id = "
              "(SELECT id FROM " + s_TableMessages + " WHERE chatId = ? AND timeSent < "
              " (SELECT timeSent FROM " + s_TableMessages + " WHERE chatId = ? AND id = ? AND isSequence = 0) "
              " ORDER BY timeSent DESC LIMIT 1);" << chatId << chatId << chatId << msgId;
          }

          *m_Dbs[profileId] << "DELETE FROM " + s_TableMessages + " WHERE chatId = ? AND id = ?;" << chatId << msgId;
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        LOG_DEBUG("cache delete %s %s", chatId.c_str(), msgId.c_str());
      }
      break;

    case DeleteOneChatRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<DeleteOneChatRequest> deleteChatRequest =
          std::static_pointer_cast<DeleteOneChatRequest>(p_Request);
        const std::string& profileId = deleteChatRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = deleteChatRequest->chatId;

        try
        {
          *m_Dbs[profileId] << "DELETE FROM " + s_TableMessages + " WHERE chatId = ?;" << chatId;

          *m_Dbs[profileId] << "DELETE FROM " + s_TableChats + " WHERE id = ?;" << chatId;
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        LOG_DEBUG("cache delete %s", chatId.c_str());
      }
      break;

    case DeleteOneContactRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<DeleteOneContactRequest> deleteContactRequest =
          std::static_pointer_cast<DeleteOneContactRequest>(p_Request);
        const std::string& profileId = deleteContactRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& contactId = deleteContactRequest->contactId;

        try
        {
          *m_Dbs[profileId] << "DELETE FROM " + s_TableContacts + " WHERE id = ?;" << contactId;
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        LOG_DEBUG("cache delete contact %s", contactId.c_str());
      }
      break;

    case MoveChatRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<MoveChatRequest> moveChatRequest = std::static_pointer_cast<MoveChatRequest>(p_Request);
        const std::string& profileId = moveChatRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = moveChatRequest->chatId;
        const std::string& newChatId = moveChatRequest->newChatId;

        try
        {
          *m_Dbs[profileId] << "BEGIN;";
          *m_Dbs[profileId] << "UPDATE OR REPLACE " + s_TableMessages + " SET chatId = ? WHERE chatId = ?;" <<
            newChatId << chatId;
          // keep chat properties of new chat if it already exists, otherwise take over those of old chat
          *m_Dbs[profileId] << "UPDATE OR IGNORE " + s_TableChats + " SET id = ? WHERE id = ?;" << newChatId << chatId;
          *m_Dbs[profileId] << "DELETE FROM " + s_TableChats + " WHERE id = ?;" << chatId;
          *m_Dbs[profileId] << "COMMIT;";
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
          RollbackTransaction(*m_Dbs[profileId]);
        }

        LOG_DEBUG("cache move chat %s to %s", chatId.c_str(), newChatId.c_str());
      }
      break;

    case UpdateMessageIsReadRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<UpdateMessageIsReadRequest> updateIsReadRequest =
          std::static_pointer_cast<UpdateMessageIsReadRequest>(p_Request);
        const std::string& profileId = updateIsReadRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = updateIsReadRequest->chatId;
        const std::string& msgId = updateIsReadRequest->msgId;
        bool isRead = updateIsReadRequest->isRead;

        try
        {
          *m_Dbs[profileId] << "UPDATE " + s_TableMessages + " SET isRead = ? WHERE chatId = ? AND id = ?;" <<
            (int)isRead << chatId << msgId;
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        LOG_DEBUG("cache update read %s %s %d", chatId.c_str(), msgId.c_str(), isRead);
      }
      break;

    case UpdateMessageIsPinnedRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<UpdateMessageIsPinnedRequest> updateIsPinnedRequest =
          std::static_pointer_cast<UpdateMessageIsPinnedRequest>(p_Request);
        const std::string& profileId = updateIsPinnedRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = updateIsPinnedRequest->chatId;
        const std::string& msgId = updateIsPinnedRequest->msgId;
        bool isPinned = updateIsPinnedRequest->isPinned;

        try
        {
          *m_Dbs[profileId] << "UPDATE " + s_TableMessages + " SET isPinned = ? WHERE chatId = ? AND id = ?;" <<
            (int)isPinned << chatId << msgId;
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        LOG_DEBUG("cache update pinned %s %s %d", chatId.c_str(), msgId.c_str(), isPinned);
      }
      break;

    case UpdateMessageFileInfoRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<UpdateMessageFileInfoRequest> updateMessageFileInfoRequest =
          std::static_pointer_cast<UpdateMessageFileInfoRequest>(p_Request);
        const std::string& profileId = updateMessageFileInfoRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = updateMessageFileInfoRequest->chatId;
        const std::string& msgId = updateMessageFileInfoRequest->msgId;
        const std::string& fileInfo = updateMessageFileInfoRequest->fileInfo;

        try
        {
          *m_Dbs[profileId] << "UPDATE " + s_TableMessages + " SET fileInfo = ? WHERE chatId = ? AND id = ?;"
                            << fileInfo << chatId << msgId;
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        LOG_DEBUG("cache update fileInfo %s %s %s", chatId.c_str(), msgId.c_str(), fileInfo.c_str());
      }
      break;

    case UpdateMessageReactionsRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<UpdateMessageReactionsRequest> updateMessageReactionsRequest =
          std::static_pointer_cast<UpdateMessageReactionsRequest>(p_Request);
        const std::string& profileId = updateMessageReactionsRequest->profileId;
        if (!m_Dbs[profileId]) return;

        if (CacheUtil::IsDefaultReactions(updateMessageReactionsRequest->reactions)) return;

        Reactions oldReactions;
        Reactions reactions = updateMessageReactionsRequest->reactions;
        const std::string& chatId = updateMessageReactionsRequest->chatId;
        const std::string& msgId = updateMessageReactionsRequest->msgId;

        try
        {
          // *INDENT-OFF*
          *m_Dbs[profileId] << "SELECT reactions FROM " + s_TableMessages + " WHERE chatId = ? AND id = ?;" <<
            chatId << msgId >>
            [&](const std::vector<char>& reactionsBytes)
            {
              if (!reactionsBytes.empty())
              {
                oldReactions = Serialization::FromBytes<Reactions>(reactionsBytes);
              }
            };
          // *INDENT-ON*
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        LOG_DEBUG("update reactions %s", msgId.c_str());
        CacheUtil::UpdateReactions(oldReactions, reactions);

        std::vector<char> reactionsBytes;
        if (!CacheUtil::IsDefaultReactions(reactions))
        {
          reactionsBytes = Serialization::ToBytes(reactions);
        }

        try
        {
          *m_Dbs[profileId] << "UPDATE " + s_TableMessages + " SET reactions = ? WHERE chatId = ? AND id = ?;"
                            << reactionsBytes << chatId << msgId;
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        LOG_DEBUG("cache update reactions %s %s", chatId.c_str(), msgId.c_str());

        {
          // Send consolidated info to ui, without holding db mutex as the handler may acquire other locks
          std::shared_ptr<NewMessageReactionsNotify> newMessageReactionsNotify =
            std::make_shared<NewMessageReactionsNotify>(profileId);
          newMessageReactionsNotify->chatId = chatId;
          newMessageReactionsNotify->msgId = msgId;
          newMessageReactionsNotify->reactions = reactions;
          lock.unlock();
          CallMessageHandler(newMessageReactionsNotify);
        }
      }
      break;

    case UpdateMuteRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<UpdateMuteRequest> updateMuteRequest =
          std::static_pointer_cast<UpdateMuteRequest>(p_Request);
        const std::string& profileId = updateMuteRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = updateMuteRequest->chatId;
        bool isMuted = updateMuteRequest->isMuted;

        try
        {
          *m_Dbs[profileId] << "INSERT INTO " + s_TableChats + " "
            "(id, isMuted) VALUES "
            "(?, ?) ON CONFLICT(id) DO UPDATE SET isMuted=?;" <<
            chatId << isMuted << isMuted;
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        LOG_DEBUG("cache update muted %s %d", chatId.c_str(), isMuted);
      }
      break;

    case UpdatePinRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<UpdatePinRequest> updatePinRequest =
          std::static_pointer_cast<UpdatePinRequest>(p_Request);
        const std::string& profileId = updatePinRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = updatePinRequest->chatId;
        bool isPinned = updatePinRequest->isPinned;
        int64_t timePinned = updatePinRequest->timePinned;

        try
        {
          *m_Dbs[profileId] << "INSERT INTO " + s_TableChats + " "
            "(id, isPinned, lastMessageTime) VALUES "
            "(?, ?, ?) ON CONFLICT(id) DO UPDATE SET isPinned=?, lastMessageTime=?;" <<
            chatId << isPinned << timePinned << isPinned << timePinned;
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        LOG_DEBUG("cache update pinned %s %d", chatId.c_str(), isPinned);
      }
      break;

    case UpdateArchivedRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<UpdateArchivedRequest> updateArchivedRequest =
          std::static_pointer_cast<UpdateArchivedRequest>(p_Request);
        const std::string& profileId = updateArchivedRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = updateArchivedRequest->chatId;
        bool isArchived = updateArchivedRequest->isArchived;

        try
        {
          *m_Dbs[profileId] << "INSERT INTO " + s_TableChats + " "
            "(id, isArchived) VALUES "
            "(?, ?) ON CONFLICT(id) DO UPDATE SET isArchived=?;" <<
            chatId << isArchived << isArchived;
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        LOG_DEBUG("cache update archived %s %d", chatId.c_str(), isArchived);
      }
      break;

    case ResetSequenceRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<ResetSequenceRequest> resetSequenceRequest =
          std::static_pointer_cast<ResetSequenceRequest>(p_Request);
        const std::string& profileId = resetSequenceRequest->profileId;
        if (!m_Dbs[profileId]) return;

        // Messages following a loss of history continuity are not adjacent to cached ones, so
        // have the next added batch perform sequence check anew, and until then serve no
        // messages from cache.
        const std::string& chatId = resetSequenceRequest->chatId;
        if (m_CheckSequence[profileId] && m_UpdatedSequence[profileId][chatId])
        {
          m_UpdatedSequence[profileId][chatId] = false;
          LOG_DEBUG("cache reset sequence %s", chatId.c_str());
        }
      }
      break;

    case AddGroupMembersRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<AddGroupMembersRequest> addGroupMembersRequest =
          std::static_pointer_cast<AddGroupMembersRequest>(p_Request);
        const std::string& profileId = addGroupMembersRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = addGroupMembersRequest->chatId;
        const std::vector<std::string>& memberIds = addGroupMembersRequest->memberIds;

        try
        {
          *m_Dbs[profileId] << "BEGIN;";
          *m_Dbs[profileId] << "DELETE FROM groupmembers WHERE chatId = ?;" << chatId;
          for (const auto& memberId : memberIds)
          {
            *m_Dbs[profileId] << "INSERT INTO groupmembers (chatId, memberId) VALUES (?, ?);"
                              << chatId << memberId;
          }
          *m_Dbs[profileId] << "COMMIT;";
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
          RollbackTransaction(*m_Dbs[profileId]);
        }

        LOG_DEBUG("cache add %d group members %s", (int)memberIds.size(), chatId.c_str());
      }
      break;

    case FetchGroupMembersRequestType:
      {
        std::unique_lock<std::mutex> lock(m_DbMutex);
        std::shared_ptr<FetchGroupMembersRequest> fetchGroupMembersRequest =
          std::static_pointer_cast<FetchGroupMembersRequest>(p_Request);
        const std::string& profileId = fetchGroupMembersRequest->profileId;
        if (!m_Dbs[profileId]) return;

        const std::string& chatId = fetchGroupMembersRequest->chatId;
        std::vector<ContactInfo> contactInfos;

        try
        {
          // *INDENT-OFF*
          *m_Dbs[profileId] << "SELECT memberId FROM groupmembers WHERE chatId = ?;" << chatId >>
            [&](const std::string& memberId)
            {
              ContactInfo ci;
              ci.id = memberId;
              contactInfos.push_back(ci);
            };
          // *INDENT-ON*
        }
        catch (const sqlite::sqlite_exception& ex)
        {
          HANDLE_SQLITE_EXCEPTION(ex);
        }

        lock.unlock();
        LOG_DEBUG("cache fetch %d group members", (int)contactInfos.size());

        if (!contactInfos.empty())
        {
          LOG_INFO("FetchGroupMembers cache handled");
          std::shared_ptr<NewGroupMembersNotify> newGroupMembersNotify =
            std::make_shared<NewGroupMembersNotify>(profileId);
          newGroupMembersNotify->chatId = chatId;
          newGroupMembersNotify->contactInfos = contactInfos;
          CallMessageHandler(newGroupMembersNotify);
        }
      }
      break;

    default:
      {
        LOG_WARNING("cache unknown request type %d", p_Request->GetRequestType());
      }
      break;
  }
}

// A failed attachment download is not a terminal state. When loading a message from the cache (ex:
// on startup) reset a failed download back to not-downloaded, so it may be re-attempted in the new
// session (ex: after connectivity is restored). Only reset when the download info (fileId) is still
// available, otherwise the attachment cannot be re-downloaded and is left marked as failed.
static std::string ResetFailedDownloadFileInfo(const std::string& p_FileInfo)
{
  if (p_FileInfo.empty()) return p_FileInfo;

  FileInfo fileInfo = ProtocolUtil::FileInfoFromHex(p_FileInfo);
  if ((fileInfo.fileStatus == FileStatusDownloadFailed) && !fileInfo.fileId.empty())
  {
    fileInfo.fileStatus = FileStatusNotDownloaded;
    return ProtocolUtil::FileInfoToHex(fileInfo);
  }

  return p_FileInfo;
}

void MessageCache::PerformFetchMessagesFrom(const std::string& p_ProfileId, const std::string& p_ChatId,
                                            const int64_t p_FromMsgIdTimeSent, const int p_Limit,
                                            std::vector<ChatMessage>& p_ChatMessages)
{
  try
  {
    // *INDENT-OFF*
    *m_Dbs[p_ProfileId] <<
      "SELECT id, senderId, text, quotedId, quotedText, quotedSender, fileInfo, reactions, timeSent, "
      "isOutgoing, isRead, isEdited, isDeleted, isPinned FROM " + s_TableMessages + " WHERE chatId = ? AND timeSent < ? "
      "ORDER BY timeSent DESC LIMIT ?;" << p_ChatId << p_FromMsgIdTimeSent << p_Limit >>
      [&](const std::string& id, const std::string& senderId, const std::string& text,
          const std::string& quotedId, const std::string& quotedText,
          const std::string& quotedSender, const std::string& fileInfo,
          std::vector<char> reactionsBytes,
          int64_t timeSent, int32_t isOutgoing, int32_t isRead, int32_t isEdited, int32_t isDeleted,
          int32_t isPinned)
      {
        ChatMessage chatMessage;
        chatMessage.id = id;
        chatMessage.senderId = senderId;
        chatMessage.text = text;
        chatMessage.quotedId = quotedId;
        chatMessage.quotedText = quotedText;
        chatMessage.quotedSender = quotedSender;
        chatMessage.fileInfo = ResetFailedDownloadFileInfo(fileInfo);
        chatMessage.timeSent = timeSent;
        chatMessage.isOutgoing = isOutgoing;
        chatMessage.isRead = isRead;
        chatMessage.isEdited = isEdited;
        chatMessage.isDeleted = isDeleted;
        chatMessage.isPinned = isPinned;

        if (!reactionsBytes.empty())
        {
          chatMessage.reactions = Serialization::FromBytes<Reactions>(reactionsBytes);
        }

        p_ChatMessages.push_back(chatMessage);
      };
    // *INDENT-ON*
  }
  catch (const sqlite::sqlite_exception& ex)
  {
    HANDLE_SQLITE_EXCEPTION(ex);
  }
}

void MessageCache::PerformFetchOneMessage(const std::string& p_ProfileId, const std::string& p_ChatId,
                                          const std::string& p_MsgId,
                                          std::vector<ChatMessage>& p_ChatMessages)
{
  try
  {
    // *INDENT-OFF*
    *m_Dbs[p_ProfileId] <<
      "SELECT id, senderId, text, quotedId, quotedText, quotedSender, fileInfo, reactions, timeSent, "
      "isOutgoing, isRead, isEdited, isDeleted, isPinned FROM " + s_TableMessages + " WHERE chatId = ? AND id = ?;" << p_ChatId << p_MsgId >>
      [&](const std::string& id, const std::string& senderId, const std::string& text,
          const std::string& quotedId, const std::string& quotedText,
          const std::string& quotedSender, const std::string& fileInfo,
          std::vector<char> reactionsBytes,
          int64_t timeSent, int32_t isOutgoing, int32_t isRead, int32_t isEdited, int32_t isDeleted,
          int32_t isPinned)
      {
        ChatMessage chatMessage;
        chatMessage.id = id;
        chatMessage.senderId = senderId;
        chatMessage.text = text;
        chatMessage.quotedId = quotedId;
        chatMessage.quotedText = quotedText;
        chatMessage.quotedSender = quotedSender;
        chatMessage.fileInfo = ResetFailedDownloadFileInfo(fileInfo);
        chatMessage.timeSent = timeSent;
        chatMessage.isOutgoing = isOutgoing;
        chatMessage.isRead = isRead;
        chatMessage.isEdited = isEdited;
        chatMessage.isDeleted = isDeleted;
        chatMessage.isPinned = isPinned;

        if (!reactionsBytes.empty())
        {
          chatMessage.reactions = Serialization::FromBytes<Reactions>(reactionsBytes);
        }

        p_ChatMessages.push_back(chatMessage);
      };
    // *INDENT-ON*
  }
  catch (const sqlite::sqlite_exception& ex)
  {
    HANDLE_SQLITE_EXCEPTION(ex);
  }
}

void MessageCache::CallMessageHandler(std::shared_ptr<ServiceMessage> p_ServiceMessage)
{
  if (m_MessageHandler)
  {
    m_MessageHandler(p_ServiceMessage);
  }
  else
  {
    LOG_WARNING("message handler not set");
  }
}
