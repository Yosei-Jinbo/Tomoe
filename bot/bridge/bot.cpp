#include "stdafx.h"

#include "network/network.h"           // _networking, _network_server
#include "network/network_internal.h"  // _frame_counter
#include "openttd.h"                    // _game_mode, GM_NORMAL
#include "debug.h"                      // Debug(), fmt::format
#include "company_func.h"          // _local_company
#include "company_type.h"          // COMPANY_SPECTATOR, CCA_NEW, CRR_NONE, CompanyID
#include "company_base.h"          // Company, CompanyEconomyEntry
#include "command_func.h"          // Command<>::Post
#include "company_cmd.h"           // CMD_COMPANY_CTRL
#include "network/network_func.h"  // _network_own_client_id

#include <sys/socket.h>
#include <netinet/in.h>
#include <arpa/inet.h>
#include <unistd.h>

#include "bot.h"

#include "safeguards.h"

static int g_fd = -1;  // 頭脳への接続. 未接続は -1.
static std::string g_rx;  // 受信した未処理バイト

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
    bool has_company = (_local_company != COMPANY_SPECTATOR);
    int64_t money = 0;
    int32_t score = 0;
    const Company *c = Company::GetIfValid(_local_company);
    if (c != nullptr) {
        money = static_cast<int64_t>(c->money);     // Money は OverflowSafeInt64
        score = c->cur_economy.performance_history; // 0〜1000
    }
    std::string msg = fmt::format("STATE frame={} company={} money={} score={}\n",
        _frame_counter, has_company ? "self" : "none", money, score);
    if(::send(g_fd, msg.data(), msg.size(), MSG_NOSIGNAL) < 0) {
        Debug(misc, 0, "bot: send failed, reconnecting next time");
        ::close(g_fd);
        g_fd = -1;
        return ;
    }

    //Go側からの応答を受信する
    char rbuf[1024];
    ssize_t r;
    while((r = ::recv(g_fd, rbuf, sizeof(rbuf), MSG_DONTWAIT)) > 0) {
        g_rx.append(rbuf, r);
    }
    if(r == 0) {
        ::close(g_fd);
        g_fd = -1;
        g_rx.clear();
        return ;
    }

    //実際の処理
    size_t pos;
    while((pos = g_rx.find('\n')) != std::string::npos) {
        std::string line = g_rx.substr(0, pos);
        g_rx.erase(0, pos+1);
        Debug(misc, 0, "bot: recv: {}", line);

        if(line == "CMD create_company") {
            Command<CMD_COMPANY_CTRL>::Post(CCA_NEW, CompanyID::Invalid(), CRR_NONE, _network_own_client_id);
            Debug(misc, 0, "bot: posted create_company");
        } else if(line.rfind("CMD chat ", 0) == 0) { // "CMD chat " で始まる
            std::string text = line.substr(9);        // "CMD chat " の後ろが本文
            NetworkClientSendChat(NETWORK_ACTION_CHAT, DESTTYPE_BROADCAST, 0, text, 0);
            Debug(misc, 0, "bot: chat: {}", text);
        }
    }
}