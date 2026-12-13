# 実習2：OpenTTD のサーバを立てて同期ログを読む

## この実習で得るもの

実習1で自作した「tick・入力の記録・状態のハッシュ・リプレイ」が、実物のゲームではどう実装されているかを見ます。OpenTTD は、全員が同じ入力から同じ計算をして同期を保つ方式（決定論的ロックステップ）のゲームで、同期のずれを調べるための記録機能を公式に備えています。

- 所要時間：2〜3時間
- 使うマシン：家の3台（[00_home-lab.md](00_home-lab.md)）。専用サーバは z440-2、画面が要る手順4以降のクライアントは gaming

## 先に読むもの（1.5〜2時間）

- [Valve "Source Multiplayer Networking"](https://developer.valvesoftware.com/wiki/Source_Multiplayer_Networking)：サーバが状態を配る方式の実例です。OpenTTD とは別の方式なので、違いを意識して読んでください。
- [Glenn Fiedler "What Every Programmer Needs To Know About Game Networking"](https://gafferongames.com/post/what_every_programmer_needs_to_know_about_game_networking/)：ロックステップからサーバ権威へ移った歴史が分かります。
- [OpenTTD "Some explanations about Desyncs"](https://github.com/OpenTTD/OpenTTD/blob/master/docs/desync.md)：この実習の手引きです。最終更新が古いので、現行版と違う箇所があるかもしれません。
- [Bettner & Terrano "1500 Archers on a 28.8"](https://zoo.cs.yale.edu/classes/cs538/readings/papers/terrano_1500arch.pdf)（任意）：ロックステップの古典です。

## 準備

3台すべてに入れます。実行ファイルは `/usr/games/openttd` です。

```bash
sudo apt install openttd openttd-opengfx                 # gaming
for h in z440-2 m720q; do
  ssh -t $h sudo apt install -y openttd openttd-opengfx  # 残りの2台
done
export PATH=$PATH:/usr/games
```

**版の違いに注意してください。** 家の3台（Ubuntu 26.04）の apt で入るのは OpenTTD 15.1 です（`apt-cache policy openttd` で確認済み）。この文書の手順と出力例は、以前に Ubuntu 24.04 で OpenTTD 13.4 を動かして確かめたものです。15.1 ではオプションやログの場所、書式が変わっている可能性があります。違っていたら、どこがどう違うかを記録してください。それ自体がソースを読む手がかりになります。

Docker で動かす場合は、[OpenTTD の専用サーバの手引き](https://wiki.openttd.org/en/Manual/Dedicated%20server)を見てください。

## 手順

### 手順1：専用サーバを起動する

z440-2 に SSH で入り、そこで起動します。手順2 のログも z440-2 の上に出ます。

```bash
ssh z440-2
openttd -D -G 12345 -d desync=3 -x
```

| オプション | 意味 |
|---|---|
| `-D` | 専用サーバとして起動する（画面なし） |
| `-G 12345` | 乱数の種を 12345 に固定する |
| `-d desync=3` | 同期の調査用の記録を出す |
| `-x` | 設定の変更をディスクに保存しない |

地図の生成が終わると、ポート 3979 で待ち受けます。ほかのマシンからは `192.168.0.13:3979` でつながります。20〜30秒ほど動かしたら、`quit` と入力するか Ctrl+C で止めてください。

### 手順2：ログを読む

記録は次の場所に出ます。

```bash
ls ~/.local/share/openttd/save/autosave/
cat ~/.local/share/openttd/save/autosave/commands-out.log
```

こちらで 13.4 を動かしたときの実際の出力です。

```
new_map: 00003039
save: 000ade1f; 00; dmp_cmds_00003039_000ade1f.sav
sync: 000ade1f; 00; a3517221; b621faa9
sync: 000ade20; 00; f72cd97d; 862394e2
save: 000ade20; 00; dmp_cmds_00003039_000ade20.sav
sync: 000ade21; 00; a813aeaf; 685d922f
sync: 000ade22; 00; 3e64dcdc; 21ba4688
```

読み方の手がかりです。

- `new_map: 00003039`：16進の 3039 は 10進の 12345 で、指定した種です。
- `sync:` の行：1つ目の値が1行ごとに1ずつ増えています。ゲーム内の日付と読めます。後ろの2つの値は、desync.md の説明（サーバは乱数生成器の状態をチェックサムとして送る）に照らすと、乱数生成器の状態と考えられます。
- `save:` の行：その時点のセーブデータ（`dmp_cmds_*.sav`）を書き出した記録です。

確かめたい場合は、OpenTTD のソースで `commands-out.log` に書き込んでいる箇所を探してください。`"sync: "` で検索すると見つかります。

### 手順3：決定論を自分の目で確かめる

同じ種で2回起動し、`sync:` の行を比べます。

```bash
A=~/.local/share/openttd/save/autosave

rm -rf ~/.local/share/openttd
timeout 25 openttd -D -G 12345 -d desync=3 -x < /dev/null > /dev/null 2>&1
grep '^sync' $A/commands-out.log > run1.txt

rm -rf ~/.local/share/openttd
timeout 25 openttd -D -G 12345 -d desync=3 -x < /dev/null > /dev/null 2>&1
grep '^sync' $A/commands-out.log > run2.txt

n=$(wc -l < run1.txt); m=$(wc -l < run2.txt); k=$(( n < m ? n : m ))
diff <(head -$k run1.txt) <(head -$k run2.txt) && echo "一致"
```

こちらで試したところ（13.4）、12行すべてが一致しました。種を `-G 999` に変えると、1行目から別の値になります。

`rm -rf ~/.local/share/openttd` は OpenTTD の設定とセーブデータをすべて消します。12月5日の時点では、gaming に OpenTTD のデータはありません。gaming で遊び始めたあとに試す場合は、消す前に退避してください。

#### 3台で比べる

次に、CPU の世代が違う3台（gaming の Ryzen 9 9950X、m720q の Core i3-8100T、z440-2）で同じことをして、`sync:` の行を比べます。gaming で次を実行します。ほかの2台の結果は SSH の標準出力で gaming に戻ってくるので、ファイルを送り合う必要はありません。

```bash
cmd='rm -rf ~/.local/share/openttd
     timeout 25 /usr/games/openttd -D -G 12345 -d desync=3 -x < /dev/null > /dev/null 2>&1
     grep "^sync" ~/.local/share/openttd/save/autosave/commands-out.log'
bash -c "$cmd" > sync-gaming.txt &
for h in z440-2 m720q; do ssh $h "$cmd" > sync-$h.txt & done
wait

k=$(wc -l sync-*.txt | sort -n | head -1 | awk '{print $1}')
echo "比べる行数：$k"
for h in z440-2 m720q; do
  if diff <(head -$k sync-gaming.txt) <(head -$k sync-$h.txt) > /dev/null
  then echo "gaming と $h：一致"
  else echo "gaming と $h：不一致"
  fi
done
```

3台を同時に動かしているので、同じ25秒でも進む日数はマシンの速さで変わります。そのため、一番短い記録の行数にそろえてから比べています。比べる行数が 0 のときは記録が出ていないので、15.1 でのログの場所を確かめてください。3台とも同じ amd64 で、同じ版の OpenTTD なので、一致すると予想されます。一致しなかったら大きな発見なので、最初に食い違った行を記録してください。

### 手順4：クライアントをつないで、操作が記録される様子を見る

z440-2 でサーバを起動したまま、gaming の別の端末でログを流します。

```bash
ssh z440-2 tail -f ~/.local/share/openttd/save/autosave/commands-out.log
```

さらに gaming の別の端末で、クライアントを2つ起動して接続します。

```bash
openttd -n 192.168.0.13:3979
```

会社を作り、道路や線路を1本引いてみてください。操作のたびにログに行が増えるはずです（こちらでは画面を操作できないため、この部分は未確認です）。増えた行を1つ選んで、次のことを読み取ってください。

- どの時点（日付と端数）で実行された操作か
- 誰（どの会社、どのクライアント）の操作か
- 操作の中身は何で表されているか

実習1の `LoggedInput{Tick, In}` と見比べると、対応が分かります。

### 手順5：遅延を入れる

gaming と z440-2 の間のゲームの通信だけに、遅延とパケットロスを入れます。やり方と注意は [00_home-lab.md](00_home-lab.md) の「遅延とパケットロスの入れ方」のとおりで、ポートを 3979 にします。

- gaming 側：宛先ポートで絞る（`match ip dport 3979 0xffff`）
- z440-2 側：送信元ポートで絞る（`match ip sport 3979 0xffff`）

両側に片道100ms（`delay 100ms 20ms loss 1%`）を入れると、往復で200msになります。ポートで絞らずに NIC 全体にかけると、SSH と Kubernetes の通信も遅れるので、必ず絞ってください。

操作してから画面に反映されるまでの時間がどう変わるかを見てください。実習1の「予測なしのクライアント」と同じ遅れ方をするか、予測のような工夫が入っているかを観察します。

OpenTTD のゲームの通信は TCP です。実習1の発展B（UDP）とは違い、失われたパケットは TCP が送り直します。パケットロスを 5% くらいまで上げたとき、画面の動きがどう変わるかも見てください。

## 確認の問い

1. 次の対応表を埋めてください。

   | 実習1（自作） | OpenTTD |
   |---|---|
   | tick | ？ |
   | `Server.Log` | ？ |
   | `State.Hash` | ？ |
   | `Replay` | ？ |

2. OpenTTD は状態全体のハッシュではなく、乱数生成器の状態を比べています。それで同期のずれを検出できるのはなぜですか。検出が遅れる、あるいは見逃すのはどんな場合ですか。desync.md に手がかりがあります。
3. 手順3で、同じ種から同じ値の列が出ました。これが別の CPU（たとえば x86 と ARM）でも成り立つために、ゲームの計算が避けるべきものは何ですか。手順3で、CPU の世代が違う3台の結果が一致したことは、この問いの答えの裏付けになりますか。ならないとしたら、何が足りませんか。
4. OpenTTD の方式（全員が同じ計算をする）と Valve の方式（サーバだけが計算して状態を配る）を、次の3点で比べてください。通信量、不正のしにくさ、あとから検証するしやすさ。
5. OpenTTD では、サーバ役のプレイヤーが不正をしたら、ほかのプレイヤーは気づけますか。気づける不正と気づけない不正を1つずつ挙げてください。

## 構想とのつながり

- 手順3は「同じ入力から同じ状態が再現できる」ことの実物での確認で、あとから検証する仕組みの前提です。
- `commands-out.log` と `dmp_cmds_*.sav` の組は、「途中の状態」と「そこからの入力の記録」です。これを別の参加者に渡せば、その区間だけをやり直して確かめられます。
- 問い5は、構想の脅威モデルの最初の1行になります。

## 発展課題（余力があれば）

### 発展A：記録からリプレイする

desync.md の手順に従い、`commands-out.log` と開始時のセーブデータから、ゲームを再生します。ソースの `DEBUG_DUMP_COMMANDS` を有効にしてビルドし直す必要があります。文書が古いので、現行版では手順が変わっているかもしれません。うまくいかない場合は、ソースのどこが変わったかを調べること自体が、エンジンの読み方の練習になります。

### 発展B：Kubernetes に載せる

OpenTTD のサーバをコンテナにして、家のクラスタで Agones の GameServer として動かします。ログの出力先を永続ボリュームにして、Pod が再起動しても記録が残るようにします。あとの段階で使う実験環境になります。

今のクラスタには StorageClass も Agones もイメージのレジストリもないので、3段階に分けて進めます。

1. **永続ボリュームを用意する。** まず [local-path-provisioner](https://github.com/rancher/local-path-provisioner) を入れて、ログの出力先にします。そのうえで z440-2 を `kubectl drain` し、Pod を gaming へ移そうとすると何が起きるかを確かめてください。local-path のボリュームはノードに縛られるので、Pod は移れないはずです。次に、NFS を使う StorageClass に替えて同じことを試し、違いを比べます。
2. **OpenTTD のコンテナイメージを作る。** Ubuntu 26.04 に apt で openttd を入れるだけの Dockerfile で足ります。gaming にはまだイメージを作る道具（docker、buildah など）がないので、入れる必要があります。作ったイメージは、00_home-lab.md の方法2で立てるレジストリに置きます。
3. **Agones を入れて GameServer にする。** 手順は [Agones "Create a Game Server"](https://agones.dev/site/docs/getting-started/create-gameserver/) のとおりです。クラスタは Kubernetes v1.37 なので、入れる前に、Agones の版ごとの対応表で v1.37 が含まれているかを確かめてください。`nodeSelector` で z440-2 に置きます。

## 詰まったら

起動時の出力と `commands-out.log` を貼ってください。操作の行の読み方は一緒に確かめられます。画面のいらない手順1〜3は、こちらからも z440-2 と m720q に SSH して、同じものを動かせます。
