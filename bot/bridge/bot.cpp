#include "stdafx.h"

#include "network/network.h"           // _networking, _network_server
#include "network/network_internal.h"  // _frame_counter
#include "openttd.h"                    // _game_mode, GM_NORMAL
#include "debug.h"                      // Debug()

#include "bot.h"

#include "safeguards.h"

/*
- 使うシンボルのヘッダ（src/ を include パスに通しているので ../ は付けない）：
  - network/network.h → _networking, _network_server
  - network/network_internal.h → _frame_counter
  - openttd.h → _game_mode, GM_NORMAL
  - debug.h → Debug()
*/

void Bot_GameLoop()
{
    if(!_networking || _network_server) return ; //自分はクライアント
    if(_game_mode != GM_NORMAL) return ; //ゲームモードが通常ではない
    if(_frame_counter % 74 == 0)
    {
        // 1ゲーム日毎に一回
        Debug(misc, 0, "bot: frame {}", _frame_counter);
    }
}