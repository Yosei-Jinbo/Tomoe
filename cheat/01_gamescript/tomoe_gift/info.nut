/* 攻撃①: サーバ役が、正規の deity コマンドで特定の会社に無から送金する。
 * 置き場所: <OpenTTD のデータディレクトリ>/game/tomoe_gift/ */
class TomoeGift extends GSInfo {
	function GetAuthor()      { return "tomoe"; }
	function GetName()        { return "TomoeGift"; }   // cfg の [game_scripts] キーと一致
	function GetShortName()   { return "TMGF"; }        // 4文字・任意
	function GetDescription() { return "Lab: the server operator gives money to one company"; }
	function GetVersion()     { return 1; }
	function GetDate()        { return "2026-12-23"; }
	function CreateInstance() { return "TomoeGift"; }   // main.nut のクラス名と一致
	function GetAPIVersion()  { return "13"; }          // 実機(13.0-RC2)と 15.1 の両方で動く

	/* default_value は API 14 以降にしか無いので、13 と共通の easy/medium/hard/custom で書く */
	function GetSettings() {
		AddSetting({name = "company", description = "Company number (1 = first)",
			min_value = 1, max_value = 15,
			easy_value = 1, medium_value = 1, hard_value = 1, custom_value = 1,
			flags = CONFIG_INGAME});
		AddSetting({name = "amount", description = "Money per gift (GBP)",
			min_value = 0, max_value = 100000000,
			easy_value = 100000, medium_value = 100000, hard_value = 100000, custom_value = 100000,
			step_size = 10000, flags = CONFIG_INGAME});
		AddSetting({name = "interval", description = "Days between gifts",
			min_value = 1, max_value = 365,
			easy_value = 30, medium_value = 30, hard_value = 30, custom_value = 30,
			flags = CONFIG_INGAME});
		AddSetting({name = "disguise", description = "Book the gift as income of the vehicles the company owns",
			easy_value = 1, medium_value = 1, hard_value = 1, custom_value = 1,
			flags = CONFIG_BOOLEAN | CONFIG_INGAME});
	}
}

RegisterGS(TomoeGift());
