# 実習環境：家のクラスタ

各実習の後半と発展課題は、家の3台のマシンを使う前提にします。基本の課題は1台で終わるように作ってあるので、まず1台で理屈どおりの現象を見て、そのあと複数台で現実とのずれを見る、という順に進めます。

## マシンと役割

| ノード | IP | CPU / メモリ | GPU | 実習での役割 |
|---|---|---|---|---|
| gaming | 192.168.0.11 | Ryzen 9 9950X（32スレッド）/ 62GB | RTX 4060 Ti、CPU 内蔵の Radeon | 手元の作業、クライアント（画面あり）、実習3の全部 |
| z440-2 | 192.168.0.13 | 12スレッド / 31GB | 未確認 | ゲームサーバ |
| m720q | 192.168.0.14 | Core i3-8100T（4コア）/ 11GB | なし | 検証役、交代先のサーバ |

- 3台とも Ubuntu 26.04、amd64 で、同じ LAN にあります。`~/.ssh/config` に登録してあるので、`ssh z440-2` のように名前で入れます。
- 3台で Kubernetes v1.37 のクラスタを組んでいます（CNI は Cilium）。m720q は control-plane で taint があるので、普通の Pod は gaming と z440-2 に載ります。
- 3台とも amd64 なので、命令セットの違いで計算結果がずれる様子（実習2の問い3）は、この環境では実験できません。考える問いとして残します。
- 複数のマシンのログを時刻で突き合わせるときは、先に `timedatectl` で3台とも時計が同期していることを確かめてください。

## 実習ごとの使い方

| 実習 | gaming | z440-2 | m720q |
|---|---|---|---|
| 実習1 課題1〜5、発展A・A2 | すべて | — | — |
| 実習1 発展B〜D | クライアント | サーバ | 検証役、交代先のサーバ |
| 実習2 手順1〜3 | 決定論の比較相手 | 専用サーバ | 決定論の比較相手 |
| 実習2 手順4〜5 | クライアント（画面） | 専用サーバ | — |
| 実習2 発展B | イメージを作る | GameServer の Pod | control-plane |
| 実習3 | すべて | — | — |

## コードの届け方

Go のプログラムは gaming でビルドし、できた実行ファイルを相手のマシンへ送って動かします。3台とも amd64 なので、gaming でビルドしたものがそのまま動きます。Go を入れるのは gaming だけで足ります。

### 方法1：ビルドから実行までを1つのコマンドにする（準備なし）

次のスクリプトを `~/bin/run-on` に保存し、`chmod +x` します。ビルドし、`rsync` で送り、SSH 越しに起動するところまでを1回で行います。

```bash
#!/usr/bin/env bash
# 使い方: run-on <ノード> <Go のパッケージ> [プログラムへの引数...]
# 例:     run-on z440-2 ./cmd/server -addr :40000
set -euo pipefail
host=$1 pkg=$2
shift 2
name=$(basename "$(cd "$pkg" && pwd)")
bin=$(mktemp -d)
trap 'rm -rf "$bin"' EXIT
CGO_ENABLED=0 go build -o "$bin/$name" "$pkg"
rsync -az "$bin/$name" "$host:run-on/"
args=""
if (( $# )); then args=$(printf '%q ' "$@"); fi
ssh -t "$host" "cd ~/run-on && exec ./$name $args"
```

- `ssh -t` をつけているので、gaming の端末で Ctrl+C を押すと、相手のマシンのプログラムも止まります。
- 3台で同時に動かすときは、端末を3つ開いて、それぞれで `run-on` を実行します。
- 送り先のマシンには何も入れる必要がありません（`rsync` は3台とも入っています）。

こちらでは gaming に Go が入っていないため、このスクリプトはまだ実行していません。

### 方法2：Kubernetes に載せる（準備あり）

[ko](https://ko.build/) を使うと、Go のコードから Dockerfile なしでコンテナイメージを作り、レジストリへ送れます。`ko apply -f k8s/` の1コマンドで、ビルドから3台への配置までが終わります。

- `kubectl logs` で、どのマシンのログも gaming から読めます。
- 置くノードはマニフェストの `nodeSelector` で決めます。
- 遅延を Pod の中だけに入れられる見込みがあります（後述）。

準備は次の4つです。今のクラスタは、まだどれも済んでいません。

1. クラスタの中にイメージのレジストリ（`registry:2`）を立てる
2. 各ノードの containerd に、そのレジストリを信頼する設定を入れる（`/etc/containerd/certs.d/<アドレス>/hosts.toml`）
3. gaming に ko を入れ、`KO_DOCKER_REPO` にレジストリのアドレスを設定する
4. マニフェストの `image:` に `ko://minigame/cmd/server` のように書く

実習1の発展は方法1で始め、実習2の発展B（k8s に載せる）に入るときに方法2を整えるのがおすすめです。レジストリは実習2の発展Bでも使います。

## 遅延とパケットロスの入れ方

1台の中なら `lo` に netem をかければ済みますが、本物の NIC にかけるときは次の2点に注意します。

- **NIC 全体にかけると、SSH と Kubernetes の通信まで遅くなります。** kubelet と control-plane（m720q）とのやり取りが遅れて、ノードが NotReady になることがあります。必ず、ゲームのポートだけにかけてください。
- **netem は送信する側にしか効きません。** 往復の両方に遅延を入れるには、両側のマシンで設定します。

次は、gaming から z440-2 のポート 40000 へ送るパケットだけに遅延を入れる例です。

```bash
DEV=$(ip -o route get 192.168.0.13 | grep -oP 'dev \K\S+')   # gaming では enp6s0、m720q では eno1
PORT=40000
sudo tc qdisc add dev $DEV root handle 1: prio bands 4
sudo tc qdisc add dev $DEV parent 1:4 handle 40: netem delay 50ms 10ms loss 1%
sudo tc filter add dev $DEV parent 1: protocol ip u32 match ip dport $PORT 0xffff flowid 1:4

tc -s qdisc show dev $DEV      # netem の行の送信数が増えていれば効いている
sudo tc qdisc del dev $DEV root  # 試し終わったら必ず戻す
```

- `prio bands 4` は帯域を4つ作ります。普段の通信は1〜3番目に入り、4番目（`1:4`）にはフィルタに合ったパケットだけが入ります。netem はその4番目にだけかけています。
- サーバ側（z440-2）では、宛先ではなく送信元のポートで絞ります。`match ip dport` を `match ip sport` に替えてください。
- SSH 越しに設定するときは、戻し忘れに備えて、一定時間後に自動で消す保険をかけておくと安心です。

```bash
sudo sh -c "sleep 600; tc qdisc del dev $DEV root" &
```

### Pod の中だけに遅延を入れる（方法2を使う場合）

Pod の中のプログラムどうしは、同じネットワークの区画を共有しています。`NET_ADMIN` の権限をつけた初期化用コンテナで Pod の `eth0` に netem をかければ、その Pod の通信だけが遅れ、ホストの SSH や kubelet には影響しないはずです。ただし、この Cilium の構成（veth 方式）で実際に効くかは、まだ確かめていません。
