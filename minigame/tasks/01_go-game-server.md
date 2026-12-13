# 実習1：Go で小さなゲームサーバを書く

## この実習で得るもの

オンラインゲームの土台になる4つの言葉を、自分のコードで説明できるようになります。

- **tick**：サーバが世界を1歩進める単位
- **状態**：その時点の世界のすべて
- **入力**：プレイヤーの操作
- **サーバ権威**：正しい状態を決めるのはサーバだけ、という取り決め

最後に、入力の記録だけから状態を再現する「リプレイ」を作ります。これは構想の「あとから検証する」部分の最小の形です。

- 所要時間：2〜3時間（発展課題は別）
- 必要なもの：Go 1.22 以上（通信もライブラリも使いません）
- 使うマシン：課題1〜5 と発展A・A2 は gaming 1台。発展B〜D は家の3台を使います（[00_home-lab.md](00_home-lab.md)）

## 先に読むもの（30〜40分）

Gabriel Gambetta "Fast-Paced Multiplayer"

- [第1部 Client-Server Game Architecture](https://www.gabrielgambetta.com/client-server-game-architecture.html)
- 第2部 Client-Side Prediction and Server Reconciliation（第1部のページ内の目次から進めます）
- [第3部 Entity Interpolation](https://www.gabrielgambetta.com/entity-interpolation.html)（任意）
- 第4部 Lag Compensation（任意）
- Live Demo（同じ目次から。遅延の値を変えて、予測とやり直しを切り替えて試せます）

課題1〜2は第1部、課題3〜4は第2部の内容です。先にデモを触っておくと、何を作るのかが分かります。

## 作るもの

実際の通信は使いません。遅延つきのキューを「回線」に見立てて、1つのプログラムの中でサーバとクライアントを動かします。遅延を好きな値に固定でき、結果が毎回同じになるので、テストで確かめられます。

```
クライアント ──入力──▶ [上り回線：N tick 遅れ] ──▶ サーバ
     ▲                                              │ 1 tick 進める
     └──── [下り回線：N tick 遅れ] ◀──状態の写し────┘
```

ゲームの内容は最小です。各プレイヤーは1次元の線の上にいて、操作は「左へ1」「右へ1」だけです。

## 準備

```bash
mkdir minigame && cd minigame
```

この文書の末尾にある3つのファイル（`go.mod`、`sim.go`、`sim_test.go`）を、そのまま保存してください。`sim.go` の中の `panic("TODO: ...")` を埋めていくのが課題です。

**テストは1つずつ実行してください。** 未実装の関数は panic するので、まとめて実行すると最初の1つで全体が止まります。

```bash
go test -run TestServerIsAuthoritative -v
```

## 課題

### 課題1：ルールを1か所に書く

`Apply` を実装します。位置に入力を1つ適用して、新しい位置を返す関数です。`DX` が -1〜+1 の範囲を超えていたら、範囲内に丸めます。

この関数はサーバもクライアントも使います。ルールが1か所にしかないことが、あとで効いてきます。

### 課題2：サーバと、待つだけのクライアント

- `Server.Step` を実装します。届いた入力を順に適用し、記録し、tick を1つ進め、状態の写しを返します。
- `Client.MakeInput` のうち、通し番号を振って `Input` を返す部分だけを書きます。
- `Client.OnSnapshot` のうち、`Pos` をサーバの値で上書きする部分だけを書きます。

```bash
go test -run 'TestServerIsAuthoritative|TestNaiveClientLags' -v
```

`TestNaiveClientLags` は、片道5 tick の遅延で、操作してから画面が動くまで10 tick かかることを確かめています。Gambetta の第1部の最後に出てくる問題です。

### 課題3：予測（返事を待たずに動かす）

`MakeInput` に1行足します。`Predict` が true なら、作った入力を自分の `Pos` にすぐ適用します。

```bash
go test -run TestPredictionAloneSnapsBack -v
```

このテストは「画面がすぐ動くこと」と「途中で画面が後ろに戻ること」の両方を確かめます。戻るのは不具合ではなく、予測だけを入れたときに必ず起きる現象です。なぜ戻るのかを、`Shown` の中身を出力して自分の目で確かめてください。

### 課題4：やり直し（サーバの返事に、未処理の入力を重ねる）

- `MakeInput`：`Reconcile` が true なら、送った入力を `pending` に覚えておきます。
- `OnSnapshot`：サーバの値で上書きしたあと、`pending` から処理済みの入力を捨て、残りを `Pos` に適用し直します。処理済みかどうかは `Snapshot.LastSeq` で分かります。

```bash
go test -run TestReconciliationIsSmooth -v
```

操作した瞬間に画面が動き、一度も戻らなくなります。

### 課題5：状態のハッシュとリプレイ

- `State.Hash`：状態から SHA-256 を計算します。バイト列の並べ方はコメントのとおりに固定します。
- `Replay`：入力の記録だけから、サーバの状態を最初から再現します。

```bash
go test -run 'TestHash|TestReplayReproducesState' -v
```

2つ目のテストは、本番の状態とリプレイの状態のハッシュが一致すること、そして記録を1か所書き換えるとハッシュが変わることを確かめます。

最後に全部まとめて通します。

```bash
go test -v
```

## 確認の問い

コードを見ずに、自分の言葉で答えてみてください。

1. 課題3で画面が戻るのは、どの tick で、何が起きたからですか。
2. 課題4の `LastSeq` がなかったら、クライアントは何に困りますか。
3. `Apply` をサーバとクライアントで別々に書いたら、どんな不具合が起きえますか。
4. `DX=100` を送る改造クライアントがいても位置が1しか進まないのは、どの行のおかげですか。逆に、クライアント側の `Apply` だけを書き換えた改造クライアントの画面には何が映りますか。
5. `Hash` でバイト列の並べ方を固定しなかった場合（たとえば map を順不同でたどった場合）、何が壊れますか。
6. `Replay` が本番と同じ状態になるために、サーバの処理が満たすべき条件は何ですか。乱数や現在時刻を使うゲームでは、どうすればその条件を保てますか。

## 構想とのつながり

| この実習で作ったもの | 構想での役割 |
|---|---|
| `Server.Log`（入力の記録） | 他の参加者に配る「検証の材料」 |
| `State.Hash` | 状態コミットメント。これに署名すれば「この状態だった」という証拠になる |
| `Replay` | 別の参加者が、あとから計算をやり直して確かめる処理 |
| 記録の書き換えでハッシュが変わるテスト | 不正の検出の最小の例 |
| `Apply` が1か所にしかないこと | 全員が同じルールで計算する、という決定論の前提 |
| Merkle の根と証明（発展A2） | 状態の一部だけを、全体を受け取らずに確かめる。もめたときの判定を1 tick に絞る |

発展C と発展D では、この表の右側の役割を、それぞれ別のマシンが受け持ちます。

## 発展課題（余力があれば）

発展A と A2 は1台で行います。発展B〜D は家の3台で行い、B → C → D の順に積み上がります。マシンへのコードの届け方と、遅延の入れ方は [00_home-lab.md](00_home-lab.md) にまとめてあります。

### 発展A・A2 の前提と流れ

発展A と A2 は、「対戦が終わったあと（または区間ごと）に、サーバの計算が正しかったかを誰かが確かめる」場面を扱います。先に、登場する人と、データの流れをまとめておきます。

#### プレイヤーは複数いる

ゲームには n 人のプレイヤーがいます（`Config.Players`）。クライアントは1人に1つで、それぞれ自分の1人分（`Client.ID`）だけを操作します。サーバは全員分の位置を1つの状態として持ちます。

```
  client 0       client 1       client 2              (n = 3)
     |              |              |
     | Input        | Input        | Input        各クライアントは自分の1人分だけ操作する
     v              v              v
  +--------------------------------------------+
  | server                                     |
  |   State{ Tick, Pos[0], Pos[1], Pos[2] }    |
  |   Log = [ {Tick, Input}, ... ]             |
  +--------------------------------------------+
```

発展A2 の Merkle Tree では、この `Pos[p]` の1つ1つが葉になります。プレイヤーが増えるほど、「全体を受け取らずに1人分だけ確かめられる」効果が大きくなります。

#### 登場する人

| 役 | すること | 持っているもの |
|---|---|---|
| プレイヤー（クライアント） | 自分の入力を送り、画面を表示する | 自分の位置（予測を含む） |
| サーバ | 毎 tick `Step` し、記録と要約を公開する | 全員の状態、`Log`、各 tick の C[t] と H[t] |
| 検証役（異議を出す人） | `Log` をリプレイし、サーバの要約と比べる | 自分で計算した状態と H[t] |
| 判定役 | もめた1 tick だけを計算し、どちらが正しいかを決める | 合意した値と、渡された証明だけ |

検証役はプレイヤーの誰かが兼ねてもかまいません。実習1ではすべてが1つのプロセス（テストのコード）の中で動きます。発展C で、検証役を別のマシン（m720q）に分けます。

#### 流れ

```
 [1] play     clients --Input--> server --Snapshot--> clients
              server: Step every tick, append Log, C[t], H[t]
                                  |
 [2] publish  server publishes Log[0..T) and H[T]
                                  |
 [3] verify   verifier: replay Log -> own C[0..T] -> own H[0..T]
              own H[T] == server's H[T] ? ---- yes ----> done
                                  | no
 [4] bisect   verifier <---- H[m] ----> server      (log2 T rounds)
              -> agreed tick a, disputed tick a+1
                                  |
 [5] judge    judge receives:
                H[a-1], C[a] (= Tick, n, R[a])   agreed state of tick a
                inputs at tick a (from Log)
                Pos[p] and its proof against R[a]
                server's C'[a+1]
              NextCommit -> correct C[a+1] -> server is right / wrong
```

| 段階 | 何が起きるか | 対応する関数 |
|---|---|---|
| [1] 対戦 | 入力を適用し、記録する。各 tick の状態を要約して、チェーンにつなぐ | `Server.Step`、`State.Hash` / `State.Commit`、`HashChain` |
| [2] 公開 | `Log` と、チェーンの最後の値 H[T] だけを公開する。H[T] は tick 0〜T のすべての状態を約束している | — |
| [3] 検証 | 検証役が自分でリプレイし、H[T] を比べる。一致すれば終わり | `StateCommits`、`HashChain` |
| [4] 二分探索 | 途中の H[m] を出し合い、「a では一致、a+1 で食い違い」の組まで絞る | `FirstMismatch`、`CheckClaim`（発展A） |
| [5] 判定 | 判定役は1回の `Step` を、入力した人の葉と証明だけで計算する | `VerifyProof`、`NextCommit`、`Judge`（発展A2） |

発展A は [3] と [4]、発展A2 は [5] と、その材料になる `Commit` を作ります。

#### 例で追う：サーバが tick 2 の Step で不正をした場合

3人（n = 3）で 4 tick（T = 4）遊んだ例で、各段階でどんなデータができ、誰が何を持つかを追います。サーバは tick 2 → 3 の `Step` で、入力がないのにプレイヤー1の位置を 5 に書き換えたとします（発展C の `-cheat-at` と同じ不正）。

**[1] 対戦：各 tick の状態、木、要約、チェーン**

```
 t             0          1          2          3           4
 input at t    p0 +1      p1 -1      p2 +1      p0 +1       -
 honest Pos    [0,0,0]    [1,0,0]    [1,-1,0]   [1,-1,1]    [2,-1,1]
 server Pos    [0,0,0]    [1,0,0]    [1,-1,0]   [1,5,1] !   [2,5,1] !
 root          R0         R1         R2         R3 | R'3    R4 | R'4
 C[t]          C0         C1         C2         C3 | C'3    C4 | C'4
 chain         H0 ------> H1 ------> H2 ------> H3 | H'3 -> H4 | H'4

 C[t] = SHA-256(t, n, R[t])        H[t] = SHA-256(H[t-1], C[t])
 "!" and "'" = the server's value differs from the honest one
```

- tick t の入力は、t → t+1 の `Step` で適用されるので、状態 t+1 に初めて表れます。
- 各 tick の状態は、葉が4つ（3人分と空き1つ）の Merkle Tree になります。その根 R[t] から C[t] を作り、C[t] をつないで H[t] を作ります。
- tick 3 から先は、サーバの値が正しい値と食い違います。チェーンなので、一度食い違うと H4 まで食い違ったままです。

**[2] 公開と [3] 検証**

```
 server   --- Log (4 inputs), H'4 --->   verifier
 verifier: replay Log -> R0..R4 -> C0..C4 -> H0..H4
           H4 != H'4  -> raise a dispute
```

**[4] 二分探索：H だけを出し合う**

```
 round   a   b   m   verifier H[m]   server H'[m]   result
   1     0   4   2   H2              H2             same -> a = 2
   2     2   4   3   H3              H'3            diff -> b = 3
 stop: a = 2 (agreed), a+1 = 3 (disputed)           log2 4 = 2 rounds
```

**[5] 判定：tick 2 の木の一部だけで、tick 3 を計算する**

```
  tick 2 (agreed)            tick 3 (judge computes)    tick 3 (server's claim)

          [R2]                       R3 *                       R'3 !
         /    \                     /    \                     /    \
      [N01]    N23               [N01]    N23 *             N01' !   N23
       / \     / \                / \     / \                / \     / \
     L0   L1  L2  [E]           L0   L1  L2* [E]           L0  L1'! L2   E
      1   -1   0                 1   -1   1                 1   5    1

 [ ] = what the judge receives     * = recomputed by the judge
 "!" = differs from the judge's result (the judge sees only C'3, not this tree)
```

判定役の手順です。

```
 1. server reveals H1, C2 and (Tick=2, n=3, R2)
      check  SHA-256(H1, C2) == H2                 H2 is agreed
      check  SHA-256(2, 3, R2) == C2
 2. server reveals C'3
      check  SHA-256(H2, C'3) == H'3               server is now bound to C'3
 3. input at tick 2, from Log: {player 2, +1}
 4. verifier gives Pos[2] = 0 and its proof [E, N01]
      check  node(N01, node(leaf(0), E)) == R2
 5. Apply: Pos[2] = 0 + 1 = 1
      R3 = node(N01, node(leaf(1), E))             same N01 and E
      C3 = SHA-256(3, 3, R3)
 6. C3 != C'3  ->  the server is wrong
```

判定役はプレイヤー1の位置を一度も見ていませんが、不正を見つけられます。判定役が使う N01 は、合意した R2 で確かめたものなので、プレイヤー1の正しい位置（-1）を含んでいます。サーバが主張する R'3 は、書き換えた位置（5）を含む N01' から作られているので、C3 と C'3 が一致しません。

Pos[2] と証明を出すのは、検証役でもサーバでもかまいません。合意した R2 と照合するので、誰が出しても嘘は通りません。

**各段階で、誰が何を持っているか**

| 段階 | サーバ | 検証役 | 判定役 |
|---|---|---|---|
| [1] 対戦 | 全員の状態 S0〜S'4、各 tick の木、C'、H' | — | — |
| [2] 公開 | （同じ） | `Log`、H'4 | — |
| [3] 検証 | （同じ） | 自分で計算した S0〜S4、各 tick の木、C、H | — |
| [4] 二分探索 | H'2、H'3 を出す | H2、H3 と比べる | — |
| [5] 判定 | H1、C2、R2、C'3 を出す | Pos[2] と証明 [E, N01] を出す | 合意した H2 と、受け取った値だけ。状態の全体は持たない |

判定役が受け取るハッシュは、プレイヤーが 1024 人でも、証明 10 個と H、C、R のいくつかで済みます。

#### この段階で置いている前提

- **決定論**：同じ `Log` からは、誰が計算しても同じ状態になります。ルールは `Apply` の1か所にあり、全員が同じものを使います。
- **最初の状態は全員が知っている**：tick 0 は全員の位置が 0 です。H[0] が食い違えば、それだけでサーバの誤りと分かります。
- **`Log` そのものは正しいとする**：入力への署名がまだないので、サーバが入力を書き換えてから記録する不正は見つけられません（発展A2 の問い5）。
- **入力が欠けていないとする**：届いた入力を「なかったこと」にされても、今の仕組みでは気づけません。
- **正直な検証役が少なくとも1人いて、期限内に異議を出す**：誰も確かめなければ、不正はそのまま通ります（発展A2 の問い6）。
- **判定役は正直**：実習ではテストのコードが判定役です。判定役も信用できない場合は、別の工夫が要ります。
- **`LastSeq` は要約に入らない**：判定には不要ですが、サーバ交代（発展D）では問題になります。

### 発展A：どの tick で食い違ったかを二分探索で見つける

2つの記録（正しいものと、1か所書き換えたもの）を受け取り、最初に状態が食い違った tick を返す関数を書きます。

- まず、各 tick の状態のハッシュを並べて、二分探索で探してみてください。
- それがうまくいかない場合があります。位置がいったん食い違っても、あとで偶然同じ値に戻ることがあるからです。どんな入力列でそうなるかを考えてください。
- 対策として、ハッシュチェーン（`H[t] = SHA-256(H[t-1] ‖ 状態[t])`）に変えます。こうすると「一度食い違ったら、以後ずっと食い違う」ようになり、二分探索が正しく動きます。

これは、検証で不一致が出たときに「どこからおかしいか」を少ない手数で突き止める方法の最小の形です。

### 発展A2：状態を Merkle Tree にして、食い違った1 tick だけで白黒をつける

発展A で「どの tick から食い違ったか」は分かるようになりました。ただし、それだけでは、サーバと異議を出した人のどちらが正しいかは決まりません。第三者に区間の全部をリプレイしてもらえば決まりますが、検証を多くの参加者に分担する構想では、1人あたりの計算をできるだけ減らしたいところです。

この発展では、状態のハッシュを Merkle Tree の根に替えます。すると、判定する人は、食い違った1 tick の1回の `Step` を、状態の必要な部分だけで計算すれば済むようになります。

#### Merkle Tree とは

状態を小さな部品（ここではプレイヤー1人の位置）に分け、部品ごとのハッシュを2つずつまとめてハッシュする、という操作を1つになるまで繰り返したものです。最後の1つを**根**と呼びます。プレイヤーが4人のときの形です。

```
                          R
                 H(0x01, N01, N23)
                /                 \
             N01                   N23
      H(0x01, L0, L1)       H(0x01, L2, L3)
         /       \             /       \
       L0         L1         L2         L3
       |          |          |          |
     Pos[0]     Pos[1]     Pos[2]     Pos[3]

  L[i] = H(0x00, Pos[i])
  状態のコミットメント = H(Tick, n, R)      n はプレイヤー数
```

- 葉のどれか1つでも変われば、根 R も変わります。根は、今の `State.Hash` と同じく状態全体の要約として使えます。
- 葉のハッシュには先頭に `0x00`、途中の節には `0x01` をつけて区別します（理由は「考えること」の問い2）。

#### 効果1：一部の値を、全体を受け取らずに確かめられる

「プレイヤー2の位置は 7 だった」ことを、根 R だけを知っている人に示したいとします。必要なのは、Pos[2] から根までの道の、隣にあるハッシュ（下の図の `[ ]`）だけです。これを**証明**と呼びます。

```
                          R            <- 手元の根と照合する
                /                 \
            [N01]                  N23   <- 計算する
                               /       \
                             L2        [L3]
                             |
                           Pos[2]      <- 確かめたい値

  受け取るもの：Pos[2] の値と、[ ] の2つのハッシュ
  確かめ方：  L2 = H(0x00, Pos[2])
              N23 = H(0x01, L2, L3)
              H(0x01, N01, N23) が R と等しいか
```

左右のどちら側に兄弟がいるかは、添字 i の2進数の各ビットで決まります（i=2 は 2進で 10 なので、下から順に「自分が左」「自分が右」）。

#### 効果2：1か所の変更で、根を少ない計算で更新できる

Pos[2] だけが変わったときは、同じ証明の道をたどって L2、N23、R を計算し直せば、新しい根が出ます。ほかの葉に触る必要はありません。

#### 効果のまとめ

| 操作 | 今の `Hash`（全体を並べる） | Merkle Tree |
|---|---|---|
| 1人分の値が状態に含まれることを確かめる | 状態の全体（n 人分）を受け取り、全部ハッシュする | 証明を log₂ n 個受け取り、log₂ n 回ハッシュする |
| 1人分が変わったあとに要約を更新する | n 人分を並べ直してハッシュする | log₂ n 回ハッシュする |
| 区間のリプレイ | 変わらない | **変わらない** |

n = 1024 人なら、log₂ n は 10 です。

最後の行が大事です。tick t の状態は tick t-1 の状態の全体から計算するので、リプレイは前から順にしか進められず、木の形にしても速くなりません。計算そのものを減らすのは、次の「異議があるときだけ二分探索する」仕組みのほうで、Merkle Tree はそれに必要なデータを小さくする役です。

#### 異議があるときだけ二分探索して、1 tick で判定する

サーバは毎 tick のコミットメント C[t] をハッシュチェーン H[t] にまとめ、最後の値 H[T] を公開しておきます。途中の値は、求められたときに出します。普段は誰もリプレイしなくてかまいません。誰かが自分でリプレイして「H[T] が合わない」と異議を出したときだけ、次のように進めます。

```
tick         0 ........ a ........ m ........ b
server       H0         Ha         H'm        H'b
challenger   H0         Ha         Hm         Hb
             ok         ok         ?          NG
```

1. 両者が一致している tick a と、食い違っている tick b から始める（最初は a = 0、b = T）。
2. 真ん中の m のチェーンの値を両者が出し、一致すれば a = m、食い違えば b = m とする。
3. b = a + 1 になるまで繰り返す（log₂(b−a) 回のやり取り）。
4. 判定役は、tick a の状態（両者が合意している）から1回だけ `Step` を計算し、C[a+1] がどちらの言い分と合うかを見る。チェーンの値から C を取り出すには、`H[a] = SHA-256(H[a-1] ‖ C[a])` となる H[a-1] と C[a] を出してもらい、計算して確かめます。

判定役が受け取るものと、行う計算は次のとおりです。

```
  両者が合意した R[a] ────────────────────────┐
                                              v
  tick a の入力（Log から）    Pos[p] と証明 ──> R[a] と照合
             │                                │
             └────────> Apply ──> 新しい Pos[p]
                                      │
                                      v
                   同じ証明の道で根を計算し直す ──> R[a+1]
                                      │
                                      v
                    H(a+1, n, R[a+1]) を両者の C[a+1] と比べる
```

判定役の計算は、区間の長さにもプレイヤーの総数にもほとんどよらず、「その tick に入力した人数 × log₂ n 回のハッシュ」で済みます。ブロックチェーンの楽観的ロールアップ（Arbitrum の不正証明など）は、この形の仕組みです。

#### 分散したときの、1人あたりの負担

| やり方 | 1人あたりの負担 | 前提 |
|---|---|---|
| 全員が全部リプレイする | 全体 | なし |
| 区間ごとに分担する（発展C の延長） | 全体 ÷ 区間の数 | 各区間に、正直な検証役が少なくとも1人いる |
| 異議があるときだけ二分探索する | 普段は0。もめたら log₂ T 回のやり取りと1回の `Step` | 誰か1人が見張っていて、期限内に異議を出す |
| Merkle Tree | データの量とハッシュの計算を log₂ n に | 上の3つと組み合わせて使う |

#### 作るもの

`merkle.go` を新しく作ります。並べ方は `Hash` と同じく固定します。

- 葉：`SHA-256(0x00 ‖ Pos[i] を int64 として8バイト、リトルエンディアン)`
- 節：`SHA-256(0x01 ‖ 左 ‖ 右)`
- 葉の数が2のべき乗でないときは、2のべき乗まで切り上げ、足りない分を空の葉 `SHA-256(0x02)` で埋める
- 状態のコミットメント：`SHA-256(Tick を8バイト ‖ n を8バイト ‖ 根)`

1. `MerkleRoot(pos []int) [32]byte` と `(State) Commit() [32]byte`
2. `Prove(pos []int, i int) [][32]byte`：葉 i の証明（下から順の兄弟のハッシュ）を返す
3. `VerifyProof(root [32]byte, n, i, value int, proof [][32]byte) bool`
4. 発展A の二分探索を、`Hash` の代わりに `Commit` のハッシュチェーンで動くように替える
5. `Judge`：tick a の根、tick a の入力、入力したプレイヤーの位置と証明、サーバが主張する C[a+1] を受け取り、主張が正しいかを返す。まずは「その tick の入力が1人分だけ」の場合で書く

テストも自分で書いてください。最低限、次を確かめます。

- 1人の位置を変えると根が変わる
- 正しい値と証明は `VerifyProof` を通り、値を1つ変えると通らない
- 葉 i の証明は、別の添字 j では通らない
- 発展C の `-cheat-at` と同じ不正を仕込んだ記録で、`Judge` がサーバの主張を退ける

#### 考えること

1. 判定役が受け取るハッシュの数と計算の回数は、区間の長さ T とプレイヤー数 n に対してどう増えますか。全部リプレイする場合と比べてください。
2. 葉と節の先頭の `0x00` と `0x01` を外すと、どんな偽の証明が作れるようになりますか。
3. 1 tick に複数人の入力があるとき、それぞれの証明を使って順に根を更新すると、どこが壊れますか。どう直せばよいですか。
4. プレイヤー同士がぶつかるルールを足したら、判定役は何人分の葉を受け取る必要がありますか。
5. 判定役は、Log の入力そのものは信用しています。サーバが入力を書き換えてから記録した場合、この仕組みで見つけられますか。見つけるには何が要りますか。
6. 異議を乱発して判定を長引かせる人がいたら、どう備えますか。逆に、誰も異議を出さなかった場合、不正はどうなりますか。

### 発展B：本物の通信に置き換えて、別のマシンで動かす

`Link` を UDP に置き換え、サーバを z440-2、クライアントを gaming で動かします。

- サーバとクライアントを、それぞれ `cmd/server` と `cmd/client` の実行ファイルにします。`Apply` などのパッケージ `minigame` は、両方から使います。
- サーバは `time.Ticker` を使い、一定の間隔（たとえば 50ms ごと、毎秒20 tick）で `Step` します。これまで「tick 数」で数えていた遅延が、ミリ秒で表れるようになります。
- `Input` と `Snapshot` をバイト列にする形式を決めます。`Hash` と同じく、並べ方を固定してください。
- 起動の例です（`run-on` は 00_home-lab.md の方法1）。

```bash
run-on z440-2 ./cmd/server -addr :40000                # 端末1
go run ./cmd/client -server 192.168.0.13:40000          # 端末2（gaming）
```

まず遅延を入れずに動かし、家の LAN での往復時間を測ります。次に、00_home-lab.md の手順で gaming と z440-2 の両方に遅延とパケットロスを入れ、テストと同じ現象（予測なしの遅れ、予測だけのときの画面の戻り）が起きるかを見ます。

確かめること：

- 入力が届かなかったとき、`LastSeq` と `pending` はどうなりますか。クライアントの画面には何が起きますか。
- 入力の順番が入れ替わったとき、同じ入力が2回届いたとき、サーバはどう扱うべきですか。
- サーバの負荷や GC で tick の間隔が乱れたとき、`Log` の Tick と実際の時刻の対応はどうなりますか。それはリプレイの結果に影響しますか。

### 発展C：検証役を別のマシンに置く

m720q で検証役を動かします。サーバは100 tick ごとに、次の3つを検証役へ送ります。

- 区間の最初の状態のハッシュ
- その区間の入力の記録
- 区間の最後の状態のハッシュ

検証役は、ひとつ前の区間で確かめた状態から続きを計算し、最後のハッシュが一致するかを出力します。そのために、`Replay` を途中の状態から始められるように書き換えます。

次に、サーバに不正を仕込みます。起動時の引数で指定した tick に、入力なしでプレイヤーの位置を書き換えるようにします（たとえば `-cheat-at 250`）。検証役がどの区間で不正を見つけるかを確かめてください。発展A の方法と組み合わせれば、区間の中のどの tick かまで絞り込めます。

考えること：

- m720q（4コア）の検証役は、本番の何倍の速さでリプレイできますか。実際に測ってください。本番より遅い検証役しかいなかったら、何が起きますか。
- 検証役は、区間の最初の状態を信用しています。それでよいのはなぜですか。一番最初の区間の「最初の状態」は、誰が決めますか。
- サーバと検証役の両方が不正をしていたら、気づけますか。

### 発展D：サーバを別のマシンへ交代する

まず、1つのプロセスの中で試します。tick 15 でサーバを止め、その時点の `State` と `LastSeq` だけを新しいサーバに渡して、続きを動かします。最後の状態が、交代しなかった場合と一致することを確かめてください。

次に、マシンをまたいで行います。z440-2 のサーバを途中で止め（Ctrl+C）、m720q で新しいサーバを起動して続きを動かします。新しいサーバに渡す状態は、発展C の検証役が最後に確かめた区間の終わりの状態にします。

確かめること：

- 交代の瞬間に回線の中を流れていた入力はどうなりますか。失われる場合、クライアントの画面には何が起きますか。
- クライアントは、新しいサーバの場所をどうやって知りますか。
- 検証役が確かめた区間の終わりから、サーバが止まった時点までの入力は、どうなりますか。
- 新しいサーバは、渡された状態が正しいことをどうやって確かめればよいですか。発展C の仕組みで足りますか。

これが「状態の引き継ぎ」の最小の形です。

## 詰まったら

書きかけの `sim.go` と、落ちたテストの出力を貼ってください。課題1〜5 の解答例はこちらで動作を確認済みです。発展A2 の解答例と、発展B〜D の複数台の部分は、まだこちらで動かしていません。

---

## ファイル1：`go.mod`

```
module minigame

go 1.22
```

## ファイル2：`sim.go`（ここを埋める）

```go
// Package minigame は、ネットワーク越しのゲームの最小モデルです。
// 実際の通信は使わず、遅延つきのキューで「回線」を模擬します。
package minigame

// 課題5では "crypto/sha256" と "encoding/binary" を import して使います。

// ---------- データ型 ----------

// Input はプレイヤーの1回の操作です。
type Input struct {
	Player int    // 誰の操作か
	Seq    uint32 // クライアントが振る通し番号（1 から）
	DX     int    // 動かしたい量。正しい値は -1, 0, +1 のどれか
}

// LoggedInput は「どの tick で適用されたか」つきの入力です。
type LoggedInput struct {
	Tick uint64
	In   Input
}

// State はゲームの状態のすべてです。
type State struct {
	Tick uint64 // 何 tick 進んだか
	Pos  []int  // Pos[p] はプレイヤー p の位置（1次元）
}

// Snapshot はサーバがクライアントに配る状態の写しです。
type Snapshot struct {
	Tick    uint64
	Pos     []int
	LastSeq []uint32 // LastSeq[p] はプレイヤー p の入力のうち、処理済みの最後の番号
}

// ---------- 課題1：ルール ----------

// Apply は位置に入力を1つ適用して、新しい位置を返します。
// サーバも、クライアントの予測も、必ずこの関数を使います。
// DX が -1〜+1 の範囲を超えていたら、範囲内に丸めます（不正な入力への備え）。
func Apply(pos int, in Input) int {
	panic("TODO: 課題1")
}

// ---------- 課題2：サーバ ----------

type Server struct {
	State   State
	LastSeq []uint32
	Log     []LoggedInput // 適用した入力の記録
	inbox   []Input       // 届いたがまだ適用していない入力
}

func NewServer(players int) *Server {
	return &Server{
		State:   State{Pos: make([]int, players)},
		LastSeq: make([]uint32, players),
	}
}

// Receive は届いた入力を受け取ります（まだ適用しません）。
func (s *Server) Receive(in Input) { s.inbox = append(s.inbox, in) }

// Step は 1 tick 進めます。
//  1. inbox の入力を届いた順に適用する（Pos と LastSeq を更新し、Log に追記する。
//     Log の Tick には「適用した時点の State.Tick」を入れる）
//  2. inbox を空にする
//  3. State.Tick を 1 増やす
//  4. 状態の写し（Snapshot）を返す。スライスは必ずコピーすること
func (s *Server) Step() Snapshot {
	panic("TODO: 課題2")
}

// ---------- 課題2〜4：クライアント ----------

type Client struct {
	ID        int
	Predict   bool // true なら、サーバの返事を待たずに自分の画面を先に動かす
	Reconcile bool // true なら、サーバの返事が来たとき未処理の入力をやり直す
	Pos       int  // 画面に表示している自分の位置
	nextSeq   uint32
	pending   []Input // 送ったが、まだサーバに処理されていない入力
}

// MakeInput は操作から Input を作ります。
//   - （課題2）通し番号を 1 から順に振って Input を作り、返す
//   - （課題3）Predict なら、自分の Pos にすぐ適用する
//   - （課題4）Reconcile なら、pending に覚えておく
func (c *Client) MakeInput(dx int) Input {
	panic("TODO: 課題2〜4")
}

// OnSnapshot はサーバから届いた状態を反映します。
//   - （課題2）Pos をサーバの値で上書きする（サーバが正しい）
//   - （課題4）Reconcile なら、pending から処理済みの入力（Seq <= LastSeq）を捨て、
//     残りを Pos に適用し直す
func (c *Client) OnSnapshot(s Snapshot) {
	panic("TODO: 課題2・4")
}

// ---------- 課題5：状態のハッシュとリプレイ ----------

// Hash は状態から SHA-256 を計算します。
// 同じ状態なら、どのマシンでも同じ値になる必要があります。
// 並べ方：Tick（8バイト、リトルエンディアン）、続けて各 Pos（int64 として8バイトずつ）。
func (s State) Hash() [32]byte {
	panic("TODO: 課題5")
}

// Replay は入力の記録だけからサーバの状態を再現します。
// 新しいサーバを作り、tick 0 から ticks-1 まで、各 tick でその tick の入力を
// Receive してから Step します。log は Tick の昇順に並んでいます。
func Replay(players int, log []LoggedInput, ticks uint64) State {
	panic("TODO: 課題5")
}

// ---------- ここから下は完成済み（読むだけでよい） ----------

// Link は片道の回線です。Send したものが Delay tick 後に Deliver で出てきます。
type Link[T any] struct {
	Delay uint64
	q     []timed[T]
}

type timed[T any] struct {
	at uint64
	v  T
}

func (l *Link[T]) Send(now uint64, v T) {
	l.q = append(l.q, timed[T]{at: now + l.Delay, v: v})
}

func (l *Link[T]) Deliver(now uint64) []T {
	var out []T
	i := 0
	for ; i < len(l.q) && l.q[i].at <= now; i++ {
		out = append(out, l.q[i].v)
	}
	l.q = l.q[i:]
	return out
}

// Config は1回の実験の設定です。
type Config struct {
	Players   int
	Delay     uint64 // 片道の遅延（tick）
	Predict   bool
	Reconcile bool
	Ticks     uint64
	// Script は「tick t にプレイヤー p が何を操作するか」を返します。ok=false なら操作なし。
	Script func(t uint64, p int) (dx int, ok bool)
}

// Result は実験の結果です。
type Result struct {
	Server  *Server
	Clients []*Client
	Shown   [][]int // Shown[p][t] は tick t の終わりにプレイヤー p の画面に出ている位置
}

// Run は設定どおりにサーバとクライアントを動かします。
func Run(cfg Config) Result {
	srv := NewServer(cfg.Players)
	up := &Link[Input]{Delay: cfg.Delay}
	down := &Link[Snapshot]{Delay: cfg.Delay}
	res := Result{Server: srv, Shown: make([][]int, cfg.Players)}
	for p := 0; p < cfg.Players; p++ {
		res.Clients = append(res.Clients, &Client{ID: p, Predict: cfg.Predict, Reconcile: cfg.Reconcile})
	}
	for t := uint64(0); t < cfg.Ticks; t++ {
		// 1. クライアントが操作を送る
		for p, c := range res.Clients {
			if dx, ok := cfg.Script(t, p); ok {
				up.Send(t, c.MakeInput(dx))
			}
		}
		// 2. サーバが届いた入力を受け取り、1 tick 進めて、状態を配る
		for _, in := range up.Deliver(t) {
			srv.Receive(in)
		}
		down.Send(t, srv.Step())
		// 3. クライアントが届いた状態を反映する
		for _, s := range down.Deliver(t) {
			for _, c := range res.Clients {
				c.OnSnapshot(s)
			}
		}
		// 4. 画面の位置を記録する
		for p, c := range res.Clients {
			res.Shown[p] = append(res.Shown[p], c.Pos)
		}
	}
	return res
}
```

## ファイル3：`sim_test.go`（変更しない）

```go
package minigame

import "testing"

// 10 tick のあいだ、毎 tick 右へ 1 動かす操作
func moveRight10(t uint64, p int) (int, bool) {
	if p == 0 && t < 10 {
		return +1, true
	}
	return 0, false
}

// 課題1・2：サーバが入力を適用し、不正な入力は丸める
func TestServerIsAuthoritative(t *testing.T) {
	r := Run(Config{Players: 1, Delay: 0, Ticks: 20, Script: moveRight10})
	if got := r.Server.State.Pos[0]; got != 10 {
		t.Fatalf("サーバ上の位置 = %d、期待は 10", got)
	}
	if got := r.Server.State.Tick; got != 20 {
		t.Fatalf("Tick = %d、期待は 20", got)
	}
	cheat := func(t uint64, p int) (int, bool) { return 100, t == 0 }
	r = Run(Config{Players: 1, Delay: 0, Ticks: 5, Script: cheat})
	if got := r.Server.State.Pos[0]; got != 1 {
		t.Fatalf("DX=100 を送ったときの位置 = %d、期待は 1（サーバが丸める）", got)
	}
}

// 課題2：予測なしだと、往復の遅延ぶん画面が遅れる
func TestNaiveClientLags(t *testing.T) {
	r := Run(Config{Players: 1, Delay: 5, Ticks: 40, Script: moveRight10})
	shown := r.Shown[0]
	if shown[9] != 0 {
		t.Fatalf("tick 9 の画面 = %d、期待は 0（まだ返事が届いていない）", shown[9])
	}
	if shown[10] != 1 {
		t.Fatalf("tick 10 の画面 = %d、期待は 1（往復 10 tick 遅れで届く）", shown[10])
	}
	if shown[39] != 10 {
		t.Fatalf("最後の画面 = %d、期待は 10", shown[39])
	}
}

// 課題3：予測だけだと、サーバの古い状態で上書きされて画面が戻る
func TestPredictionAloneSnapsBack(t *testing.T) {
	r := Run(Config{Players: 1, Delay: 5, Ticks: 40, Predict: true, Script: moveRight10})
	shown := r.Shown[0]
	if shown[4] != 5 {
		t.Fatalf("tick 4 の画面 = %d、期待は 5（予測ですぐ動く）", shown[4])
	}
	back := false
	for i := 1; i < len(shown); i++ {
		if shown[i] < shown[i-1] {
			back = true
		}
	}
	if !back {
		t.Fatalf("画面が一度も戻らなかった。予測だけなら戻るはず: %v", shown)
	}
	if shown[39] != 10 {
		t.Fatalf("最後の画面 = %d、期待は 10", shown[39])
	}
}

// 課題4：予測＋やり直しなら、すぐ動き、戻らない
func TestReconciliationIsSmooth(t *testing.T) {
	r := Run(Config{Players: 1, Delay: 5, Ticks: 40, Predict: true, Reconcile: true, Script: moveRight10})
	shown := r.Shown[0]
	for i := 0; i < 10; i++ {
		if shown[i] != i+1 {
			t.Fatalf("tick %d の画面 = %d、期待は %d: %v", i, shown[i], i+1, shown)
		}
	}
	for i := 10; i < len(shown); i++ {
		if shown[i] != 10 {
			t.Fatalf("tick %d の画面 = %d、期待は 10: %v", i, shown[i], shown)
		}
	}
}

// 2人が別々に動く操作
func twoPlayers(t uint64, p int) (int, bool) {
	switch p {
	case 0:
		return +1, t%2 == 0
	default:
		return -1, t%3 == 0
	}
}

// 課題5：同じ状態は同じハッシュ、違う状態は違うハッシュ
func TestHash(t *testing.T) {
	a := State{Tick: 3, Pos: []int{1, -2}}
	b := State{Tick: 3, Pos: []int{1, -2}}
	if a.Hash() != b.Hash() {
		t.Fatal("同じ状態なのにハッシュが違う")
	}
	for _, c := range []State{
		{Tick: 4, Pos: []int{1, -2}},
		{Tick: 3, Pos: []int{1, -3}},
		{Tick: 3, Pos: []int{-2, 1}},
	} {
		if a.Hash() == c.Hash() {
			t.Fatalf("違う状態なのにハッシュが同じ: %+v", c)
		}
	}
}

// 課題5：入力の記録だけから、同じ状態を再現できる。記録を書き換えると見破れる
func TestReplayReproducesState(t *testing.T) {
	r := Run(Config{Players: 2, Delay: 3, Ticks: 30, Predict: true, Reconcile: true, Script: twoPlayers})
	srv := r.Server
	if len(srv.Log) == 0 {
		t.Fatal("Log が空。Step で記録しているか確認")
	}
	got := Replay(2, srv.Log, srv.State.Tick)
	if got.Hash() != srv.State.Hash() {
		t.Fatalf("リプレイ結果 %+v が本番 %+v と一致しない", got, srv.State)
	}
	forged := append([]LoggedInput(nil), srv.Log...)
	forged[2].In.DX = -forged[2].In.DX
	if Replay(2, forged, srv.State.Tick).Hash() == srv.State.Hash() {
		t.Fatal("記録を書き換えたのにハッシュが一致してしまった")
	}
}
```
