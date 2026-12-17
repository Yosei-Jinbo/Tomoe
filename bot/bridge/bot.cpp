/* docs/bot-brain-design.md の成長ループ版に対応するブリッジ.
 * 原則: 1 回呼ばれたら「足りないものを 1 つだけ」進める. 毎回ゲームの状態を見て次の一手を決める.
 * 乱数・時刻は使わない. 候補の順序はすべて ID 昇順か決まった走査順. */

#include "stdafx.h"

#include "network/network.h"           // _networking, _network_server
#include "network/network_internal.h"  // _frame_counter
#include "network/network_func.h"      // _network_own_client_id, NetworkClientSendChat
#include "openttd.h"                    // _game_mode, GM_NORMAL
#include "debug.h"                      // Debug(), fmt::format
#include "company_func.h"               // _local_company
#include "company_type.h"
#include "company_base.h"               // Company
#include "command_func.h"               // Command<>::Post
#include "company_cmd.h"
#include "misc_cmd.h"                   // CMD_INCREASE_LOAN / CMD_DECREASE_LOAN
#include "road_cmd.h"                   // CMD_BUILD_ROAD / LONG_ROAD / ROAD_DEPOT
#include "station_cmd.h"                // CMD_BUILD_ROAD_STOP
#include "vehicle_cmd.h"                // CMD_BUILD_VEHICLE / START_STOP_VEHICLE
#include "order_cmd.h"                  // CMD_INSERT_ORDER
#include "town.h"
#include "road_map.h"
#include "road_func.h"
#include "station_map.h"
#include "station_base.h"
#include "roadstop_base.h"
#include "depot_base.h"
#include "roadveh.h"
#include "engine_base.h"
#include "engine_func.h"
#include "cargotype.h"
#include "order_base.h"
#include "tilearea_type.h"
#include "newgrf_roadstop.h"
#include "map_func.h"
#include "core/backup_type.hpp"

#include <sys/socket.h>
#include <netinet/in.h>
#include <arpa/inet.h>
#include <unistd.h>
#include <charconv>
#include <queue>
#include <set>
#include <unordered_map>

#include "bot.h"

#include "safeguards.h"

static int g_fd = -1;     // 頭脳への接続. 未接続は -1.
static std::string g_rx;  // 受信した未処理バイト

static const uint BOT_PERIOD = 74;        // 何フレームごとに動くか
static const uint BOT_TOWN_RADIUS = 31;   // 町の中心から候補を探す範囲（一辺）
static const uint BOT_MAX_TOWN_DIST = 96; // これより遠い町には進出しない
static const uint BOT_PATH_MARGIN = 12;   // 経路探索の範囲に足す余白
static const uint BOT_COST_ROAD = 1;      // 既存の道路を通るコスト
static const uint BOT_COST_NEW = 4;       // 新しく道路を引くコスト

/* ====================== 観測 ====================== */

static std::vector<const Station *> bot_my_bus_stations()
{
	std::vector<const Station *> out;
	for (const Station *st : Station::Iterate()) {
		if (st->owner == _local_company && st->bus_stops != nullptr) out.push_back(st);
	}
	return out; // ID 昇順
}

static const Depot *bot_my_road_depot()
{
	for (const Depot *d : Depot::Iterate()) {
		if (IsRoadDepotTile(d->xy) && IsTileOwner(d->xy, _local_company)) return d;
	}
	return nullptr;
}

static std::vector<const RoadVehicle *> bot_my_buses()
{
	std::vector<const RoadVehicle *> out;
	for (const RoadVehicle *v : RoadVehicle::Iterate()) {
		if (v->owner == _local_company && v->IsFrontEngine()) out.push_back(v);
	}
	return out;
}

/* タイル t から方向 d へ道路が出ているか */
static bool bot_has_bit(TileIndex t, DiagDirection d)
{
	if (IsNormalRoadTile(t)) return (GetRoadBits(t, RTT_ROAD) & DiagDirToRoadBits(d)) != ROAD_NONE;
	if (IsDriveThroughStopTile(t)) return DiagDirToAxis(d) == GetDriveThroughStopAxis(t);
	return false;
}

static bool bot_linked(TileIndex a, TileIndex b)
{
	DiagDirection d = DiagdirBetweenTiles(a, b);
	return bot_has_bit(a, d) && bot_has_bit(b, ReverseDiagDir(d));
}

/* 最初の路線（町の中）がそろっているか: バス停 2 つ・デポ・デポ入口の接続 */
static bool bot_initial_route_ready()
{
	if (bot_my_bus_stations().size() < 2) return false;
	const Depot *d = bot_my_road_depot();
	if (d == nullptr) return false;
	DiagDirection dir = GetRoadDepotDirection(d->xy);
	return bot_has_bit(TileAddByDiagDir(d->xy, dir), ReverseDiagDir(dir));
}

/* ---- 路線: 2 番目以降の各バス停 b について（それより前に作った最寄りのバス停 a, b）を 1 路線とする ---- */

struct BotRoute {
	const Station *a;
	const Station *b;
};

static std::vector<BotRoute> bot_routes()
{
	std::vector<BotRoute> out;
	auto st = bot_my_bus_stations();
	for (size_t i = 1; i < st.size(); i++) {
		const Station *best = st[0];
		for (size_t j = 1; j < i; j++) {
			if (DistanceManhattan(st[j]->xy, st[i]->xy) < DistanceManhattan(best->xy, st[i]->xy)) best = st[j];
		}
		out.push_back({best, st[i]});
	}
	return out;
}

static bool bot_bus_on_route(const RoadVehicle *v, const BotRoute &r)
{
	auto orders = v->Orders();
	if (orders.size() < 2) return false;
	return orders[0].IsType(OT_GOTO_STATION) && orders[0].GetDestination().ToStationID() == r.a->index &&
			orders[1].IsType(OT_GOTO_STATION) && orders[1].GetDestination().ToStationID() == r.b->index;
}

static uint bot_waiting(const Station *st, CargoType pass)
{
	const GoodsEntry &ge = st->goods[pass];
	return ge.HasData() ? ge.GetData().cargo.TotalCount() : 0;
}

/* ====================== 最初の路線（町の中） ====================== */

/* コマンドを送る前に, 手元で「試しに実行」して通るかを確かめる（状態は変えない）.
 * マルチプレイでは送ったコマンドの成否が返ってこないので, 通る候補だけを送る. */
template <Commands Tcmd, typename... Targs>
static bool bot_test(Targs... args)
{
	Backup<CompanyID> cur_company(_current_company, _local_company);
	bool ok = Command<Tcmd>::Do(DoCommandFlags{}, args...).Succeeded();
	cur_company.Restore();
	return ok;
}

static DiagDirection bot_stop_dir(TileIndex t)
{
	return (GetRoadBits(t, RTT_ROAD) == ROAD_X) ? DIAGDIR_NE : DIAGDIR_SE; // 通り抜け型は軸だけ使われる
}

/* 最初の町: すでにバス停があればその町. 無ければ人口が最大の町（同数は ID の小さい町）. */
static const Town *bot_first_town()
{
	auto stations = bot_my_bus_stations();
	if (!stations.empty()) return stations[0]->town;
	const Town *best = nullptr;
	for (const Town *t : Town::Iterate()) {
		if (best == nullptr || t->cache.population > best->cache.population) best = t;
	}
	return best;
}

/* 町の中のまっすぐな道路タイルのうち, バス停を実際に置けるものを, 中心に近い順に 1 つ返す */
static TileIndex bot_pick_stop_tile(const Town *town, TileIndex avoid, uint min_dist)
{
	for (TileIndex t : SpiralTileSequence(town->xy, BOT_TOWN_RADIUS)) {
		if (!IsNormalRoadTile(t) || HasRoadWorks(t)) continue;
		RoadBits bits = GetRoadBits(t, RTT_ROAD);
		if (bits != ROAD_X && bits != ROAD_Y) continue;
		if (avoid != INVALID_TILE && DistanceManhattan(t, avoid) < min_dist) continue;
		if (!bot_test<CMD_BUILD_ROAD_STOP>(t, (uint8_t)1, (uint8_t)1, RoadStopType::Bus, true, bot_stop_dir(t),
				GetRoadTypeRoad(t), ROADSTOP_CLASS_DFLT, (uint16_t)0, StationID::Invalid(), false)) continue;
		return t;
	}
	return INVALID_TILE;
}

static bool bot_post_stop(TileIndex t)
{
	Debug(misc, 0, "bot: build stop at tile {}", t.base());
	return Command<CMD_BUILD_ROAD_STOP>::Post(t, 1, 1, RoadStopType::Bus, true, bot_stop_dir(t),
		GetRoadTypeRoad(t), ROADSTOP_CLASS_DFLT, 0, StationID::Invalid(), false);
}

static void bot_build_depot(const Town *town)
{
	for (TileIndex t : SpiralTileSequence(town->xy, BOT_TOWN_RADIUS)) {
		if (!IsTileType(t, MP_CLEAR) || !IsTileFlat(t)) continue;
		for (DiagDirection dir = DIAGDIR_BEGIN; dir < DIAGDIR_END; dir++) {
			TileIndex road = TileAddByDiagDir(t, dir);
			if (!IsValidTile(road) || !IsNormalRoadTile(road)) continue;
			if (GetRoadBits(road, RTT_ROAD) == ROAD_NONE) continue;
			if (!bot_test<CMD_BUILD_ROAD_DEPOT>(t, GetRoadTypeRoad(road), dir)) continue;
			Debug(misc, 0, "bot: build depot at tile {}", t.base());
			Command<CMD_BUILD_ROAD_DEPOT>::Post(t, GetRoadTypeRoad(road), dir);
			return;
		}
	}
	Debug(misc, 0, "bot: no place for a depot in town {}", town->index);
}

/* CMD build_bus_route: 最初の路線に足りないものを 1 つ建てる */
static void bot_build_bus_route()
{
	const Town *town = bot_first_town();
	if (town == nullptr) return;

	auto stations = bot_my_bus_stations();
	if (stations.size() < 2) {
		TileIndex avoid = stations.empty() ? INVALID_TILE : stations[0]->bus_stops->xy;
		/* 2 つ目はなるべく離す. 小さい町で見つからなければ, 間隔を詰めて探し直す. */
		for (uint min_dist : {8, 5, 3}) {
			TileIndex t = bot_pick_stop_tile(town, avoid, min_dist);
			if (t != INVALID_TILE) { bot_post_stop(t); return; }
		}
		Debug(misc, 0, "bot: no place for a bus stop in town {}", town->index);
		return;
	}

	const Depot *depot = bot_my_road_depot();
	if (depot == nullptr) { bot_build_depot(town); return; }

	DiagDirection dir = GetRoadDepotDirection(depot->xy);
	TileIndex road = TileAddByDiagDir(depot->xy, dir);
	if (IsNormalRoadTile(road) && !bot_has_bit(road, ReverseDiagDir(dir))) {
		Command<CMD_BUILD_ROAD>::Post(road, DiagDirToRoadBits(ReverseDiagDir(dir)), GetRoadTypeRoad(road), DRD_NONE, TownID::Invalid());
	}
}

/* ====================== 進出（町と町を結ぶ） ====================== */

struct BotPlan {
	bool active = false;
	TownID town = TownID::Invalid(); // 進出先の町
	std::vector<TileIndex> path;     // 既存のバス停 → 進出先のバス停予定地
	uint tries = 0;                  // 呼ばれた回数（進まなければ打ち切る）
};
static BotPlan g_plan;
static std::set<TownID> g_failed_towns; // 経路が無い・建設に失敗した町

static bool bot_town_served(const Town *t, const std::vector<const Station *> &stations)
{
	for (const Station *st : stations) if (st->town == t) return true;
	return false;
}

static uint bot_dist_to_network(const Town *t, const std::vector<const Station *> &stations, const Station **nearest = nullptr)
{
	uint best = UINT_MAX;
	for (const Station *st : stations) {
		uint d = DistanceManhattan(t->xy, st->bus_stops->xy);
		if (d < best) { best = d; if (nearest != nullptr) *nearest = st; }
	}
	return best;
}

/* まだ進出できる町の数（観測として頭脳に送る） */
static uint bot_towns_left()
{
	auto stations = bot_my_bus_stations();
	if (stations.empty()) return 0;
	uint n = 0;
	for (const Town *t : Town::Iterate()) {
		if (bot_town_served(t, stations) || g_failed_towns.contains(t->index)) continue;
		if (bot_dist_to_network(t, stations) <= BOT_MAX_TOWN_DIST) n++;
	}
	return n;
}

/* タイル t に方向 d の道路片を足せるか（すでにあれば可） */
static bool bot_can_add_bit(TileIndex t, DiagDirection d, TileIndex goal)
{
	if (bot_has_bit(t, d)) return true;
	if (t == goal) return false;                   // 予定地はまっすぐなまま残す（軸の方向からだけ入る）
	if (!IsTileFlat(t)) return false;              // 斜面には引かない
	if (IsNormalRoadTile(t)) return !HasRoadWorks(t);
	return IsTileType(t, MP_CLEAR) || IsTileType(t, MP_TREES);
}

/* A*. 4 方向, 既存道路は安く, 平らな空き地と木にだけ新設. 同点はタイル番号の小さい順（決定論）. */
static std::vector<TileIndex> bot_find_path(TileIndex start, TileIndex goal)
{
	uint x0 = std::min(TileX(start), TileX(goal)), x1 = std::max(TileX(start), TileX(goal));
	uint y0 = std::min(TileY(start), TileY(goal)), y1 = std::max(TileY(start), TileY(goal));
	x0 = (x0 > BOT_PATH_MARGIN) ? x0 - BOT_PATH_MARGIN : 1;
	y0 = (y0 > BOT_PATH_MARGIN) ? y0 - BOT_PATH_MARGIN : 1;
	x1 = std::min(x1 + BOT_PATH_MARGIN, Map::SizeX() - 2);
	y1 = std::min(y1 + BOT_PATH_MARGIN, Map::SizeY() - 2);

	using Node = std::pair<uint, uint32_t>; // (f, タイル番号)
	std::priority_queue<Node, std::vector<Node>, std::greater<Node>> open;
	std::unordered_map<uint32_t, uint> g;
	std::unordered_map<uint32_t, uint32_t> parent;

	g[start.base()] = 0;
	open.emplace(DistanceManhattan(start, goal), start.base());

	while (!open.empty()) {
		auto [f, cur_raw] = open.top();
		open.pop();
		TileIndex cur{cur_raw};
		uint gc = g[cur_raw];
		if (f > gc + DistanceManhattan(cur, goal)) continue; // 古いエントリ

		if (cur == goal) {
			std::vector<TileIndex> path{goal};
			while (path.back() != start) path.push_back(TileIndex{parent[path.back().base()]});
			std::reverse(path.begin(), path.end());
			return path;
		}

		for (DiagDirection d = DIAGDIR_BEGIN; d < DIAGDIR_END; d++) {
			TileIndexDiffC diff = TileIndexDiffCByDiagDir(d);
			uint nx = TileX(cur) + diff.x, ny = TileY(cur) + diff.y;
			if (nx < x0 || nx > x1 || ny < y0 || ny > y1) continue;
			TileIndex nt = TileXY(nx, ny);

			uint step;
			if (bot_linked(cur, nt)) {
				step = BOT_COST_ROAD;
			} else if (bot_can_add_bit(cur, d, goal) && bot_can_add_bit(nt, ReverseDiagDir(d), goal)) {
				step = BOT_COST_NEW;
			} else {
				continue;
			}

			uint ng = gc + step;
			auto it = g.find(nt.base());
			if (it != g.end() && it->second <= ng) continue;
			g[nt.base()] = ng;
			parent[nt.base()] = cur_raw;
			open.emplace(ng + DistanceManhattan(nt, goal), nt.base());
		}
	}
	return {};
}

/* 経路のうち, まだつながっていない最初の区間を 1 つ建てる. 何か Post したら true. */
static bool bot_road_step(const std::vector<TileIndex> &p)
{
	for (size_t i = 0; i + 1 < p.size(); i++) {
		TileIndex a = p[i], b = p[i + 1];
		if (bot_linked(a, b)) continue;
		DiagDirection d = DiagdirBetweenTiles(a, b);

		/* バス停タイルには道路片を足せないので, 隣のタイル側だけ足す */
		if (IsDriveThroughStopTile(a)) {
			return Command<CMD_BUILD_ROAD>::Post(b, DiagDirToRoadBits(ReverseDiagDir(d)), ROADTYPE_ROAD, DRD_NONE, TownID::Invalid());
		}
		if (IsDriveThroughStopTile(b)) {
			return Command<CMD_BUILD_ROAD>::Post(a, DiagDirToRoadBits(d), ROADTYPE_ROAD, DRD_NONE, TownID::Invalid());
		}

		/* 同じ向きが続くかぎり 1 本の直線として伸ばす */
		size_t j = i + 1;
		while (j + 1 < p.size() && DiagdirBetweenTiles(p[j], p[j + 1]) == d && !IsDriveThroughStopTile(p[j + 1])) j++;
		TileIndex end = p[j];
		Debug(misc, 0, "bot: build road {} -> {}", a.base(), end.base());
		/* ScriptRoad::BuildRoad と同じ呼び方（両端はタイルの中心まで, 障害物があれば失敗） */
		return Command<CMD_BUILD_LONG_ROAD>::Post(end, a, ROADTYPE_ROAD, DiagDirToAxis(d), DRD_NONE, a < end, !(a < end), true);
	}
	return false;
}

/* CMD expand: 進出を 1 手進める（計画 → 道路 → バス停 → 完了） */
static void bot_expand()
{
	auto stations = bot_my_bus_stations();
	if (stations.empty()) return;

	if (!g_plan.active) {
		/* 進出先: まだ行っていない町のうち, 自社のバス停に一番近いもの（同点は ID の小さい町） */
		const Town *target = nullptr;
		const Station *from = nullptr;
		uint best = UINT_MAX;
		for (const Town *t : Town::Iterate()) {
			if (bot_town_served(t, stations) || g_failed_towns.contains(t->index)) continue;
			const Station *near = nullptr;
			uint d = bot_dist_to_network(t, stations, &near);
			if (d <= BOT_MAX_TOWN_DIST && d < best) { best = d; target = t; from = near; }
		}
		if (target == nullptr) return;

		TileIndex goal = bot_pick_stop_tile(target, INVALID_TILE, 0);
		std::vector<TileIndex> path;
		if (goal != INVALID_TILE) path = bot_find_path(from->bus_stops->xy, goal);
		if (path.empty()) {
			Debug(misc, 0, "bot: no path to town {}", target->index.base());
			g_failed_towns.insert(target->index);
			return;
		}
		Debug(misc, 0, "bot: plan town {} path length {}", target->index.base(), path.size());
		g_plan = {true, target->index, std::move(path), 0};
		return;
	}

	/* 進まないまま呼ばれ続けたら, この町はあきらめる */
	if (++g_plan.tries > g_plan.path.size() + 30) {
		Debug(misc, 0, "bot: give up town {}", g_plan.town.base());
		g_failed_towns.insert(g_plan.town);
		g_plan = {};
		return;
	}

	if (bot_road_step(g_plan.path)) return;

	TileIndex goal = g_plan.path.back();
	if (!(IsDriveThroughStopTile(goal) && IsTileOwner(goal, _local_company))) {
		if (IsNormalRoadTile(goal)) bot_post_stop(goal);
		return;
	}

	Debug(misc, 0, "bot: town {} connected", g_plan.town.base());
	g_plan = {};
}

/* ====================== バスの購入 ====================== */

static EngineID bot_pick_bus_engine()
{
	for (const Engine *e : Engine::IterateType(VEH_ROAD)) {
		if (!IsEngineBuildable(e->index, VEH_ROAD, _local_company)) continue;
		if (!RoadTypeIsRoad(e->VehInfo<RoadVehicleInfo>().roadtype)) continue; // 路面電車を除く
		CargoType c = e->GetDefaultCargoType();
		if (!IsValidCargoType(c) || !IsCargoInClass(c, CargoClass::Passengers)) continue;
		return e->index; // 買える旅客車のうち ID 最小
	}
	return EngineID::Invalid();
}

/* CMD buy_bus route=<k>: 路線 k にバスを 1 台足す手順を 1 つ進める（購入 → 行き先 2 つ → 発車） */
static void bot_buy_bus(uint k)
{
	auto routes = bot_routes();
	const Depot *depot = bot_my_road_depot();
	if (k >= routes.size() || depot == nullptr) return;
	const BotRoute &r = routes[k];

	/* 準備中のバス（行き先が 2 つ未満, またはデポで止まっている）があれば, それを仕上げる */
	for (const RoadVehicle *v : bot_my_buses()) {
		VehicleOrderID n = v->GetNumOrders();
		if (n < 2) {
			Order order;
			order.MakeGoToStation(n == 0 ? r.a->index : r.b->index);
			order.SetStopLocation(OrderStopLocation::FarEnd); // 既定値(NearEnd)は列車専用で, バスでは拒否される
			Command<CMD_INSERT_ORDER>::Post(v->tile, v->index, n, order);
			return;
		}
		if (v->IsStoppedInDepot()) {
			Command<CMD_START_STOP_VEHICLE>::Post(v->tile, v->index, false);
			return;
		}
	}

	EngineID eid = bot_pick_bus_engine();
	if (eid == EngineID::Invalid()) return;
	Debug(misc, 0, "bot: buy bus for route {}", k);
	Command<CMD_BUILD_VEHICLE>::Post(depot->xy, eid, true, INVALID_CARGO, INVALID_CLIENT_ID);
}

/* ====================== 通信 ====================== */

static int bot_try_connect()
{
	int fd = ::socket(AF_INET, SOCK_STREAM, 0);
	if (fd < 0) return -1;

	sockaddr_in addr{};
	addr.sin_family = AF_INET;
	addr.sin_port = htons(7777);
	::inet_pton(AF_INET, "127.0.0.1", &addr.sin_addr);

	if (::connect(fd, (sockaddr *)&addr, sizeof(addr)) != 0) {
		::close(fd);
		return -1;
	}
	return fd;
}

/* ROUTE 行（路線ごと）を並べ, 最後に STATE 行を置く. 頭脳は STATE を受けた時点で判断する. */
static std::string bot_make_report()
{
	std::string out;
	const Company *c = Company::GetIfValid(_local_company);
	auto routes = bot_routes();
	auto buses = bot_my_buses();
	CargoType pass = GetCargoTypeByLabel(CT_PASSENGERS);

	for (size_t k = 0; k < routes.size(); k++) {
		uint running = 0;
		int64_t profit = 0;
		for (const RoadVehicle *v : buses) {
			if (!bot_bus_on_route(v, routes[k]) || v->IsStoppedInDepot()) continue;
			running++;
			profit += static_cast<int64_t>(v->GetDisplayProfitLastYear());
		}
		uint waiting = IsValidCargoType(pass) ? bot_waiting(routes[k].a, pass) + bot_waiting(routes[k].b, pass) : 0;
		out += fmt::format("ROUTE id={} buses={} waiting={} profit={}\n", k, running, waiting, profit);
	}

	out += fmt::format("STATE frame={} company={} money={} score={} loan={} maxloan={} route={} expanding={} towns_left={}\n",
		_frame_counter,
		c != nullptr ? "self" : "none",
		c != nullptr ? static_cast<int64_t>(c->money) : 0,
		c != nullptr ? c->cur_economy.performance_history : 0,
		c != nullptr ? static_cast<int64_t>(c->current_loan) : 0,
		c != nullptr ? static_cast<int64_t>(c->GetMaxLoan()) : 0,
		(c != nullptr && bot_initial_route_ready()) ? 1 : 0,
		g_plan.active ? 1 : 0,
		c != nullptr ? bot_towns_left() : 0);
	return out;
}

static void bot_handle_line(const std::string &line)
{
	Debug(misc, 0, "bot: recv: {}", line);

	if (line == "CMD create_company") {
		Command<CMD_COMPANY_CTRL>::Post(CCA_NEW, CompanyID::Invalid(), CRR_NONE, _network_own_client_id);
	} else if (line.starts_with("CMD chat ")) {
		NetworkClientSendChat(NETWORK_ACTION_CHAT, DESTTYPE_BROADCAST, 0, line.substr(9), 0);
	} else if (Company::GetIfValid(_local_company) == nullptr) {
		return; // これより下は会社が無いと実行できない
	} else if (line == "CMD loan") {
		Command<CMD_INCREASE_LOAN>::Post(LoanCommand::Interval, 0);
	} else if (line == "CMD repay") {
		Command<CMD_DECREASE_LOAN>::Post(LoanCommand::Interval, 0);
	} else if (line == "CMD build_bus_route") {
		bot_build_bus_route();
	} else if (line == "CMD expand") {
		bot_expand();
	} else if (line.starts_with("CMD buy_bus route=")) {
		uint k = 0;
		std::string_view num = std::string_view(line).substr(18);
		if (std::from_chars(num.data(), num.data() + num.size(), k).ec == std::errc()) bot_buy_bus(k);
	}
}

void Bot_GameLoop()
{
	if (!_networking || _network_server) return;
	if (_game_mode != GM_NORMAL) return;
	if (_frame_counter % BOT_PERIOD != 0) return;

	if (g_fd < 0) {
		g_fd = bot_try_connect();
		if (g_fd < 0) return;
		Debug(misc, 0, "bot: connected to brain");
	}

	std::string msg = bot_make_report();
	if (::send(g_fd, msg.data(), msg.size(), MSG_NOSIGNAL) < 0) {
		::close(g_fd);
		g_fd = -1;
		return;
	}

	char rbuf[1024];
	ssize_t r;
	while ((r = ::recv(g_fd, rbuf, sizeof(rbuf), MSG_DONTWAIT)) > 0) g_rx.append(rbuf, r);
	if (r == 0) {
		::close(g_fd);
		g_fd = -1;
		g_rx.clear();
		return;
	}

	size_t pos;
	while ((pos = g_rx.find('\n')) != std::string::npos) {
		std::string line = g_rx.substr(0, pos);
		g_rx.erase(0, pos + 1);
		bot_handle_line(line);
	}
}
