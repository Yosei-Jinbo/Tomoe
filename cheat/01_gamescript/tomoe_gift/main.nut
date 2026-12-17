class TomoeGift extends GSController {
	function Start();
	function PickCategory(company);
}

/* 会社が実際に持っている乗り物の種類の収入に見せかける。何も無ければ「その他」。 */
function TomoeGift::PickCategory(company)
{
	if (!GSController.GetSetting("disguise")) return GSCompany.EXPENSES_OTHER;

	local mode = GSCompanyMode(company);
	local counts = {};
	local vehicles = GSVehicleList();
	for (local v = vehicles.Begin(); !vehicles.IsEnd(); v = vehicles.Next()) {
		local t = GSVehicle.GetVehicleType(v);
		counts[t] <- (t in counts) ? counts[t] + 1 : 1;
	}
	local best = null;
	foreach (t, n in counts) {
		if (best == null || n > counts[best]) best = t;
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
	local last = GSDate.GetCurrentDate();
	while (true) {
		this.Sleep(37); // 半日
		local now = GSDate.GetCurrentDate();
		if (now - last < GSController.GetSetting("interval")) continue;

		local company = GSController.GetSetting("company") - 1;
		if (GSCompany.ResolveCompanyID(company) == GSCompany.COMPANY_INVALID) continue;

		last = now;
		local amount = GSController.GetSetting("amount");
		local category = this.PickCategory(company);
		/* ここは deity モード。INVALID_TILE なら画面に金額のアニメーションも出ない。 */
		local ok = GSCompany.ChangeBankBalance(company, amount, category, GSMap.TILE_INVALID);
		GSLog.Info("gift company=" + (company + 1) + " amount=" + amount + " category=" + category + " ok=" + ok);
	}
}
