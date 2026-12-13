# （タイトル）
（概要）
（特に〜という問題に対し、〜を解決し、〜というインパクトを社会に与えるものである）⇦ 最後に書く

## （社会課題）
<!--（誰が何に困っているかの概略; 今回は3者：プレイヤー・有志の運営者・ゲームの配布者,公式であれば）-->
ゲーム会社ではなく有志が動かすゲームサーバでは, 運営の継続もゲームの正しさも, サーバを動かす1人に任されており, その1人が抜けたり不正をしたりすると, そのゲームのプレイヤー全員が影響を受けるという課題がある.
<!--（前提の列挙）-->
ゲームの中には, 会社がサーバのプログラム（専用サーバ）を配布し, 誰でも自分でサーバを立てられるものがある. ここには3者が関わる. サーバに接続して遊ぶプレイヤー, そのサーバを自分の PC や借りたサーバで動かす有志の運営者, 専用サーバを配るゲームの配布者である.
<!--（そこで起きる3者の負担についての概略; ~や~が問題）-->
このとき, サーバに関する権限と負担が有志の運営者1人に集中している. このため, 3者はそれぞれ課題を抱えている. プレイヤーは安全性・可用性の面で運営者に依存しており, 運営者はサーバのレンタル費用や電気代と, コードの更新やバックアップの手間を1人で背負い, 配布者は配ったサーバが条件どおりに動いているかを確かめられない.

<!--（以下 \itemize などで課題を列挙; 実際にどのような困り言があるかの事例）-->
3者の課題を, 実際の事例とともに以下に示す.

**プレイヤー：安全性と可用性を運営者に依存している**
- **運営者による改変**: サーバがゲームの結果を決める方式では, 運営者がサーバを改変しても, プレイヤーは外から確かめられない. Microsoft も, 通信を暗号化しても参加者の端末をホストにすると不正の余地が残ると説明している [[Microsoft Learn](https://learn.microsoft.com/nb-no/xbox/playfab/multiplayer/mpintro)]. 実際に, 有志の Minecraft サーバ MinecraftOnline では, 運営側に入り込んだ人物がサーバのビルドを改変し, コマンドの実行やプレイヤーのメールとログの閲覧ができる状態にした（2022〜23年）[[MinecraftOnline の報告](https://minecraftonline.com/wiki/2022-23_Gradle_Backdoor_Attack)].
- **運営の停止**: サーバは運営者が続けられなくなった時点で止まり, そのワールドでは遊べなくなる. 実際に, Minecraft サーバの寿命の中央値は2か月で [[調査](https://dl.acm.org/doi/pdf/10.1145/3555191)], 累計100万人超が訪れた Emenbee Realms も運営者の闘病で閉鎖した [[Minecraft 公式](https://www.minecraft.net/en-us/article/remembering-pendar2)].

**有志の運営者：運営にかかる負担を1人で背負っている**
- **維持費**: サーバの借り賃や電気代は, 誰も遊んでいない時間も含めて運営者が払い続ける（国内のレンタルで月約4,000〜1万円 [[ConoHa for GAME](https://gamepedia.jp/game-server/archives/1491)]）. 実際に, 1日約800人が使った MC.GG は, 高校生の運営者2人が費用を払えず立ち行かなくなった [[元開発者の証言](https://shotbow.net/magazine/issue-2/shotbow-magazine-issue-2.pdf#page=13)].
- **更新の遅れ**: 欠陥の修正版が出ても, 更新するかどうかとその作業は, 各運営者に任されている. 実際に, Log4Shell ではチャット1行でサーバを乗っ取れる欠陥が見つかり, 開発元が修正版を急いで配ったが, 適用は運営者ごとの作業になった（2021年）[[BleepingComputer](https://www.bleepingcomputer.com/news/security/minecraft-rushes-out-patch-for-critical-log4j-vulnerability/)].

**ゲームの配布者：配ったサーバが改変されず不正なく動作していることを確認できない**
- **改変による不正**: 運営者がサーバに手を加えても, 配布者は通報されるまで気づけない. 実際に, Counter-Strike: Global Offensive ではプロフィールや所持品の表示を偽装していた運営者がおり, Valve はその運営者のサーバ登録トークンを永久に無効化した（2016年）[[Counter-Strike 公式](https://blog.counter-strike.net/server_guidelines/)].
- **偽のサーバ**: サーバ一覧に載ったサーバが正規のものかは, 一覧の情報だけでは分からない. 実際に, Rust では別のサーバへ誘導する偽サーバや, 人数を水増ししたサーバが見つかり, 開発元が後からブロックした [[Rust 開発報告](https://rust.facepunch.com/news/devblog-33)].
- **公開の制限**: 配ったサーバが誰にどう動かされるかを管理できないため, 配布者はサーバの公開そのものを控えることがある. 実際に, Call of Duty: Black Ops 2 は不正対策を重視してサーバファイルを公開せず, プレイヤーがサーバを借りることもできなくした（2012年）[[Shacknews](https://www.shacknews.com/article/76005/call-of-duty-black-ops-2-security-servers-detailed)]. サービス終了時についても, 欧州のゲーム業界団体 Video Games Europe は, 有志のサーバではプレイヤーのデータ保護などの対策が働かないまま権利者が責任を負うとして, 有志のサーバは必ずしも代わりにならないと表明した（2025年）[[GamingOnLinux](https://www.gamingonlinux.com/2025/07/video-games-europe-release-a-statement-on-stop-killing-games)].

<!-- ※ 実際に件数なり数なりを出したい（一つだとただのネット記事の列挙になりそうなので, 具体的にどの程度のインパクトがあるのかを調査するべき）
     ※ 数字は2026年12月の調査レポートからの引用. 一次資料での確認がまだ. 「適用は運営者ごとの作業になった」が Log4Shell の記事にあるかも要確認. 配布者側は件数（無効化した GSLT の数など）が未調査.
     ※ 外した事例（別の節で使えるかも）:
       Mr. Green Gaming（管理者アカウントから会員約27,000人が流出. フォーラムの情報で, 機密性は今回の範囲外のため外した）https://www.bitdefender.com/en-gb/blog/hotforsecurity/online-games-community-breached-using-inactive-admin-account-credentials
       Survival Servers（レンタル事業者で顧客約12.9万人, セーブと管理用パスワードが露出）https://www.survivalservers.com/community/lounge/june-2022-notice-of-data-breach.8161/
       5,216コミュニティの研究（初期の管理者が決定と費用を負担）https://pmc.ncbi.nlm.nih.gov/articles/PMC6622466/
       不正対策を理由に公開を見送った例: DUCKSIDE https://steamcommunity.com/app/2682580/discussions/0/4846526093721980474/ , SCUM https://steamcommunity.com/app/513710/discussions/0/6057990917764174194/ （どちらもバイナリ解析によるチート開発の懸念で, 今回は防がない側. 脅威モデルの範囲外の例に使う）
     ※ 公開の制限の補足（2026-12-13 確認）:
       Call of Duty: Black Ops（前作）は公開の代わりにレンタルに限った. Treyarch の Mark Lamia は「サーバファイルを外に出すと問題が起きる. それがレンタルにした主な理由の一つ」と説明（PC Gamer の本文は取得できず, 検索結果の抜粋で確認）https://www.pcgamer.com/hard-questions-black-ops-2-multiplayer-cheats-dedicated-servers-lan-support/
       Video Games Europe の声明は2025年7月, 欧州市民イニシアチブへの応答. 原文 "Private servers are not always a viable alternative option for players ..." と "these proposals would curtail developer choice by making these video games prohibitively expensive to create". 公式ページ https://www.videogameseurope.eu/news/statement-on-stop-killing-games/ は404で, 報道（GamingOnLinux, Insider Gaming https://insider-gaming.com/video-games-europe-stop-killing-games/ ）で確認.
       懸念の中心はデータ保護とコンテンツの管理. 本提案と重なるのは「管理できないサーバに責任を負えない」部分だけ.
       Minecraft 公式サーバ一覧の「掲載は安全の保証ではない」https://findmcserver.com/rules は, 子どものオンラインの安全の話なので使わなかった. -->



## 解決したい課題
<!--（〜が課題なので〜を解決したい; 社会課題から導いた, 解決策が満たすべき条件. 手段（TPM, 再生など）は書かず, 機能要件の節と分ける）-->
上記の課題を解決するには, 次の条件を同時に満たす必要がある.

| 条件 | 対応する課題 |
|---|---|
| 運営者を信頼せずに, サーバが正しく動いていることを確かめられる | プレイヤー：運営者による改変／配布者：改変による不正, 偽のサーバ |
| 運営者が抜けても, 同じワールドで遊び続けられる | プレイヤー：運営の停止 |
| レンタルに頼らず, 遊ぶ人の家庭用 PC で動く | 運営者：維持費 |
| 配布者が認可したバージョンだけを動かし, 配布者がいつでも止められる | 運営者：更新の遅れ／配布者：改変による不正 |
| 配布された専用サーバを改変せずに使える | 配布者：新しい開発を求めると, 公開のハードルが上がる |


## （先行事例）
（上の4つの条件と制約を軸に, 先行事例を表で比べる（○△×））
（候補: Pterodactyl での有志運営, レンタル, Agones, AVM, dstack・Confidential Containers, SharedWorld・HostHop, MUD・Dojo）
（なので4つの条件と制約を同時に満たすものがなく, 今回の課題を解決することができない）


## （前提と脅威モデル）
（今回のプロジェクトが対象とする状況は〜の通りである）
（前提としているゲームやその他の環境）⇦ これどこに入れようかな. \itemize の構造を崩すものなんか変な気はする. 
（以下 \itemize で列挙）
    （プレイヤー）
    （有志の運営者）
    （ゲームの配布者）

（特に今回の懸念は上記の主体が悪意のある行動を行うケースである. 具体的には次の脅威モデルを考えている.）
（以下 \itemize で列挙）
    （プレイヤー）
    （有志の運営者）
    （ゲームの配布者）
※ （今回例外とするもの; 多分バイナリ自体の脆弱性とかは今回考えないはず. なので, 最低限の隔離環境でできたら嬉しい, 程度にするのがいいかな.）


## （機能要件）
（今回のプロジェクトで, 実現したい機能要件）

## （困難）未定
（以下 \itemize 今回のシステムを実現する上での困難）
（Claudeとともに考えた, 以下では修正するかもしれない旨を書く）


## （アプローチ）未定, VM仮想化とかかな.
（今回のChallengeを解決するためのアプローチ）
（Claudeとともに考えた, 以下では修正するかもしれない旨を書く）


## （目標）
（以降, 未踏人材になりたいだの, 社会に与えるインパクトなり, なんなりを書く）


## 以降 技術の整理, 今回のGCPのために自身の目標・進捗・ゴールから逆算したことを書いていく.