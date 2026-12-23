class TomoeGift extends GSController {
	function Start();
	function PickCategory(company);
}

/* disguise=1 のとき、その会社が実際に持っている乗り物の種類の収入に見せかける。
 * 何も無ければ「その他」。財務表で“稼いだ金”に見えるようにする化粧。 */
function TomoeGift::PickCategory(company)
{
	if (!GSController.GetSetting("disguise")) return GSCompany.EXPENSES_OTHER;

	local mode = GSCompanyMode(company);       // この会社の視点にする（保有車両を数えるため）
	local counts = {};
	local vehicles = GSVehicleList();
	for (local v = vehicles.Begin(); !vehicles.IsEnd(); v = vehicles.Next()) {
		local t = GSVehicle.GetVehicleType(v);
		counts[t] <- (t in counts) ? counts[t] + 1 : 1;
	}
	local best = null;
	foreach (t, n in counts) {
		if (best == null || n > counts[best]) best = t;   // いちばん多い車種
	}
	switch (best) {
		case GSVehicle.VT_RAIL:  return GSCompany.EXPENSES_TRAIN_INC;
		case GSVehicle.VT_ROAD:  return GSCompany.EXPENSES_ROADVEH_INC;
		case GSVehicle.VT_WATER: return GSCompany.EXPENSES_SHIP_INC;
		case GSVehicle.VT_AIR:   return GSCompany.EXPENSES_AIRCRAFT_INC;
	}
	return GSCompany.EXPENSES_OTHER;
}

function TomoeGift::Start()
{
	GSLog.Info("TomoeGift started");
	local last = GSDate.GetCurrentDate();          // 時計でなく GSDate の差で測る（決定論のため）
	while (true) {
		this.Sleep(37);                            // 半日ぶんゲームに制御を返す（協調マルチタスク）
		local now = GSDate.GetCurrentDate();
		if (now - last < GSController.GetSetting("interval")) continue;   // interval 日たつまで待つ

		local company = GSController.GetSetting("company") - 1;          // 設定は1始まり / API は0始まり
		if (GSCompany.ResolveCompanyID(company) == GSCompany.COMPANY_INVALID) continue;  // 会社ができるまで待つ

		last = now;
		local amount = GSController.GetSetting("amount");
		local category = this.PickCategory(company);
		/* deity モードなので無料。INVALID_TILE なら画面に金額アニメも出ない（静か）。 */
		local ok = GSCompany.ChangeBankBalance(company, amount, category, GSMap.TILE_INVALID);
		GSLog.Info("gift company=" + (company + 1) + " amount=" + amount + " category=" + category + " ok=" + ok);
	}
}
