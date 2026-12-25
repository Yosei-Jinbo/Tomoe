#ifndef TOMOE_CHEAT_H
#define TOMOE_CHEAT_H

#include "network/network_type.h"   // ClientID

struct CommandPacket;

/* ③ なりすまし注入などのコンソールコマンド（cheat_sell / cheat_drop）を登録する。 */
void Cheat_RegisterConsole();

/* ④ 握りつぶし: true を返すと, その client のコマンドは採用されない（捨てる）。 */
bool Cheat_FilterIncoming(ClientID id, const CommandPacket &cp);

#endif /* TOMOE_CHEAT_H */
