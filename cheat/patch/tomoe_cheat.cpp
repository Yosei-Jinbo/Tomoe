/* 攻撃③④: 改変サーバ側のチート。
 *  ③ なりすまし … bot の会社名義でコマンド（車両売却）を注入する。
 *  ④ 握りつぶし … 特定 client のコマンドを採用せず捨てる。
 * いずれも OPTION_CHEAT=ON のときだけビルドされ, サーバコンソールから操作する。 */

#include "stdafx.h"

#include "console_internal.h"          // IConsole::CmdRegister, ConsoleHookResult, CHR_*
#include "console_func.h"              // IConsolePrint
#include "console_type.h"              // CC_DEFAULT 等
#include "company_base.h"              // Company
#include "company_func.h"              // _current_company
#include "vehicle_base.h"             // Vehicle
#include "vehicle_cmd.h"              // CMD_SELL_VEHICLE
#include "misc_cmd.h"                 // CMD_INCREASE_LOAN, LoanCommand
#include "command_func.h"             // Command<>
#include "core/backup_type.hpp"       // Backup
#include "network/network.h"          // _network_server, NetworkAvailable
#include "network/network_type.h"     // ClientID, INVALID_CLIENT_ID
#include "network/network_internal.h" // CommandPacket

#include "tomoe_cheat.h"

#include <charconv>

#include "safeguards.h"

/* ④ の対象。この client のコマンドを捨てる。INVALID = 何もしない。 */
static ClientID g_drop_client = INVALID_CLIENT_ID;

bool Cheat_FilterIncoming(ClientID id, const CommandPacket &)
{
	return id == g_drop_client;   // true なら握りつぶし
}

/* サーバ上でのみ実行を許可するフック（console_cmds.cpp の ConHookServerOnly 相当）。 */
static ConsoleHookResult CheatHookServerOnly(bool echo)
{
	if (!_network_server) {
		if (echo) IConsolePrint(CC_ERROR, "This command is only available to a network server.");
		return CHR_DISALLOW;
	}
	return CHR_ALLOW;
}

/* ③ なりすまし: 最初の会社の先頭車両を1つ, その会社名義で売る。
 * 注意: 道路/鉄道車両は「車庫で停車中」でないと売れない（OpenTTD の仕様）。
 * 走行中のバスでは売却は拒否される（注入自体は成立し desync は出ない）。確実に
 * 「見える」なりすましが欲しいときは cheat_loan を使う。 */
static bool ConCheatSell(std::span<std::string_view>)
{
	for (const Company *c : Company::Iterate()) {
		for (const Vehicle *v : Vehicle::Iterate()) {
			if (v->owner != c->index || !v->IsFrontEngine()) continue;
			Backup<CompanyID> cur(_current_company, c->index);
			Command<CMD_SELL_VEHICLE>::Post(v->tile, v->index, false, false, INVALID_CLIENT_ID);
			cur.Restore();
			IConsolePrint(CC_DEFAULT, "cheat: tried to sell a vehicle as company {} (only lands if it is stopped in a depot).", c->index + 1);
			return true;
		}
	}
	IConsolePrint(CC_ERROR, "cheat: no vehicle found.");
	return true;
}

/* ③' なりすまし（確実版）: 最初の会社名義で借入を最大化する。フラグ無しの命令で
 * 常に成立し, record.log の loan= / money= が跳ねるので観察しやすい。 */
static bool ConCheatLoan(std::span<std::string_view>)
{
	for (const Company *c : Company::Iterate()) {
		Backup<CompanyID> cur(_current_company, c->index);
		Command<CMD_INCREASE_LOAN>::Post(LoanCommand::Max, (Money)0);
		cur.Restore();
		IConsolePrint(CC_DEFAULT, "cheat: maxed out the loan as company {}.", c->index + 1);
		return true;
	}
	IConsolePrint(CC_ERROR, "cheat: no company found.");
	return true;
}

/* ④ 握りつぶし対象を設定/解除。'cheat_drop <client-id>' / 'cheat_drop off' */
static bool ConCheatDrop(std::span<std::string_view> argv)
{
	if (argv.size() != 2) {
		IConsolePrint(CC_HELP, "Drop all commands from a client. Usage: 'cheat_drop <client-id>' or 'cheat_drop off'.");
		return true;
	}
	if (argv[1] == "off") {
		g_drop_client = INVALID_CLIENT_ID;
		IConsolePrint(CC_DEFAULT, "cheat: drop disabled.");
		return true;
	}
	uint32_t n = 0;
	auto [ptr, ec] = std::from_chars(argv[1].data(), argv[1].data() + argv[1].size(), n);
	if (ec != std::errc() || ptr != argv[1].data() + argv[1].size()) {
		IConsolePrint(CC_ERROR, "cheat: invalid client-id.");
		return true;
	}
	g_drop_client = static_cast<ClientID>(n);
	IConsolePrint(CC_DEFAULT, "cheat: dropping commands from client {}.", n);
	return true;
}

void Cheat_RegisterConsole()
{
	IConsole::CmdRegister("cheat_sell", ConCheatSell, CheatHookServerOnly);
	IConsole::CmdRegister("cheat_loan", ConCheatLoan, CheatHookServerOnly);
	IConsole::CmdRegister("cheat_drop", ConCheatDrop, CheatHookServerOnly);
}
