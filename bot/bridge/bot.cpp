#include "stdafx.h"

#include "network/network.h"           // _networking, _network_server
#include "network/network_internal.h"  // _frame_counter
#include "openttd.h"                    // _game_mode, GM_NORMAL
#include "debug.h"                      // Debug(), fmt::format

#include <sys/socket.h>
#include <netinet/in.h>
#include <arpa/inet.h>
#include <unistd.h>

#include "bot.h"

#include "safeguards.h"

static int g_fd = -1;  // 頭脳への接続. 未接続は -1.

// brainのGoへ繋ぐ
static int bot_try_connect()
{
    int fd = ::socket(AF_INET, SOCK_STREAM, 0);
    if(fd < 0) return -1;

    sockaddr_in addr{};
    addr.sin_family = AF_INET;
    addr.sin_port = htons(7777);
    ::inet_pton(AF_INET, "127.0.0.1", &addr.sin_addr);

    if(::connect(fd, (sockaddr*)&addr, sizeof(addr)) != 0) {
        ::close(fd);
        return -1;
    }

    return fd;
}

void Bot_GameLoop()
{
    if(!_networking || _network_server) return ; //自分はクライアント
    if(_game_mode != GM_NORMAL) return ; //ゲームモードが通常ではない
    if(_frame_counter % 74 != 0) return ; //74フレームに1回だけ実行する

    //まだ繋がってない
    if(g_fd < 0) {
        g_fd = bot_try_connect();
        if(g_fd < 0) {
            Debug(misc, 0, "bot: brain not reachable");
            return ;
        }
        Debug(misc, 0, "bot: connected to brain");
    }

    //STATEをGo側に送る
    std::string msg = fmt::format("STATE frame={} company=none money=0 score=0\n", _frame_counter);
    if(::send(g_fd, msg.data(), msg.size(), MSG_NOSIGNAL) < 0) {
        Debug(misc, 0, "bot: send failed, reconnecting next time");
        ::close(g_fd);
        g_fd = -1;
    }
}