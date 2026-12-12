// uilistview.cpp
//
// Copyright (c) 2019-2026 Kristofer Berggren
// All rights reserved.
//
// nchat is distributed under the MIT license, see LICENSE for details.

#include "uilistview.h"

#include "strutil.h"
#include "uicolorconfig.h"
#include "uiconfig.h"
#include "uidrawutil.h"
#include "uimodel.h"

// Returns whether the string has right-to-left characters.
static bool HasRtl(const std::wstring& p_Str)
{
  for (wchar_t wc : p_Str)
  {
    const bool isRtl =
      ((wc >= 0x0590) && (wc <= 0x08FF)) || // hebrew, arabic, syriac, thaana, nko, etc
      ((wc >= 0xFB1D) && (wc <= 0xFDFF)) || // hebrew and arabic presentation forms-a
      ((wc >= 0xFE70) && (wc <= 0xFEFF)) || // arabic presentation forms-b
      ((wc >= 0x10800) && (wc <= 0x10FFF)) || // other right-to-left scripts
      ((wc >= 0x1E800) && (wc <= 0x1EFFF)); // adlam, arabic mathematical symbols, etc
    if (isRtl) return true;
  }

  return false;
}

UiListView::UiListView(const UiViewParams& p_Params)
  : UiViewBase(p_Params)
{
  if (m_Enabled)
  {
    int paddedY = m_Y + 1;
    int paddedX = m_X + 1;
    m_PaddedH = m_H - 2;
    m_PaddedW = m_W - 2;
    int marginW = (m_PaddedW > 0) ? 1 : 0; // right margin, used in Draw()
    m_PaddedWin = newwin(m_PaddedH, m_PaddedW + marginW, paddedY, paddedX);

    static int colorPair = UiColorConfig::GetColorPair("list_color");
    static int attribute = UiColorConfig::GetAttribute("list_attr");

    werase(m_Win);
    wbkgd(m_Win, attribute | colorPair | ' ');
    wnoutrefresh(m_Win);
  }
}

UiListView::~UiListView()
{
  if (m_PaddedWin != nullptr)
  {
    delwin(m_PaddedWin);
    m_PaddedWin = nullptr;
  }
}

void UiListView::Draw()
{
  if (!m_Enabled || !m_Dirty) return;
  m_Dirty = false;

  curs_set(0);

  static int colorPair = UiColorConfig::GetColorPair("list_color");
  static int attribute = UiColorConfig::GetAttribute("list_attr");
  static int attributeSelected = UiColorConfig::GetAttribute("list_attr_selected");
  static int colorPairUnread = UiColorConfig::GetColorPair("list_color_unread");
  static bool hasColorSelected = UiColorConfig::HasColor("list_color_selected");
  static int colorPairSelected = hasColorSelected ? UiColorConfig::GetColorPair("list_color_selected") : colorPair;

  int index = std::max(0, m_Model->GetCurrentChatIndexLocked());
  const std::vector<std::pair<std::string, std::string>>& p_ChatVec = m_Model->GetChatVecLocked();

  const bool emojiEnabled = m_Model->GetEmojiEnabledLocked();
  std::vector<std::string> names;
  std::vector<bool> unreads;
  for (auto& chatPair : p_ChatVec)
  {
    const std::string& name = m_Model->GetContactListNameLocked(chatPair.first, chatPair.second, true /*p_AllowId*/,
                                                                true /*p_AllowAlias*/);
    bool isUnread = m_Model->GetChatIsUnreadLocked(chatPair.first, chatPair.second);
    names.push_back(name);
    unreads.push_back(isUnread);
  }

  werase(m_PaddedWin);
  wbkgd(m_PaddedWin, attribute | colorPair | ' ');
  wattron(m_PaddedWin, attribute | colorPair);

  if (!names.empty())
  {
    int height = m_PaddedH;
    int count = names.size();
    int offset = std::min(std::max(0, index - ((height - 1) / 2)), std::max(0, count - height));
    int last = std::min((height + offset), count);
    for (int i = offset; i < last; ++i)
    {
      if (i == index)
      {
        wattroff(m_PaddedWin, attribute);
        wattron(m_PaddedWin, attributeSelected);
        if (hasColorSelected)
        {
          wattroff(m_PaddedWin, colorPair);
          wattron(m_PaddedWin, colorPairSelected);
        }
      }

      int y = i - offset;
      std::string name = names[i];
      if (!emojiEnabled)
      {
        name = StrUtil::Textize(name);
      }

      std::wstring wname = StrUtil::TrimPadWString(StrUtil::ToWString(name), m_PaddedW);

      // selected color takes precedence over unread color for the highlighted row
      const bool useUnreadColor = unreads[i] && !((i == index) && hasColorSelected);
      if (useUnreadColor)
      {
        wattroff(m_PaddedWin, colorPair);
        wattron(m_PaddedWin, colorPairUnread);
      }

      UiDrawUtil::AddWStr(m_PaddedWin, y, 0, wname);

      if (unreads[i])
      {
        static const std::string unreadIndicator = " " + UiConfig::GetStr("unread_indicator");
        static const std::wstring wunread = StrUtil::ToWString(unreadIndicator);
        UiDrawUtil::AddWStr(m_PaddedWin, y, (m_PaddedW - StrUtil::WStringWidth(wunread)), wunread);
      }

      if (useUnreadColor)
      {
        wattroff(m_PaddedWin, colorPairUnread);
        wattron(m_PaddedWin, colorPair);
      }

      if (i == index)
      {
        wattroff(m_PaddedWin, attributeSelected);
        wattron(m_PaddedWin, attribute);
        if (hasColorSelected)
        {
          wattroff(m_PaddedWin, colorPairSelected);
          wattron(m_PaddedWin, colorPair);
        }
      }

      // terminals supporting right-to-left text reorder each screen row as a whole, so a
      // right-to-left name may extend into the history view. a blank with strong
      // left-to-right direction (braille blank) in the right margin keeps it in the list.
      if (HasRtl(wname))
      {
        UiDrawUtil::AddWStr(m_PaddedWin, y, m_PaddedW, L"\u2800");
      }
    }
  }

  wattroff(m_PaddedWin, attribute | colorPair);
  wnoutrefresh(m_PaddedWin);
}
