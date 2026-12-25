#!/usr/bin/env bash
# ローカルの実験場。127.0.0.1 だけで待ち受けるサーバと、画面なしのクライアントを立てる。
# 普段の ~/.config/openttd と ~/.local/share/openttd には触らない。
#
#   lab.sh server <dir> [openttd の引数...]   サーバを前面で起動（コンソールは標準入力）
#   lab.sh client <dir> <会社番号>            画面なしクライアント。254 = 新しい会社を作る, 255 = 観戦
#   lab.sh watch  <dir>                       画面ありの観戦クライアント（255固定）。必ず bot（client）の後に起動する
#   環境変数: PORT（既定 3990）, GS=1（①のゲームスクリプトを有効化）, GIFT="amount=...,interval=..."
#            GAME=<file.sav>（⑦用: 新規生成でなく指定セーブを読み込んで起動）
#   OPENTTD（既定 ../openttd/build/openttd）= 使う実行ファイル。bot と同じビルドでないと版が合わず接続を拒否される。
set -eu
here=$(cd "$(dirname "$0")" && pwd)
mode=$1; dir=$(mkdir -p "$2" && cd "$2" && pwd); shift 2
port=${PORT:-3990}
# bot（openttd/build）と同じビルドを既定にする。システムの openttd（版違い）だと bot がつながらない。
openttd=${OPENTTD:-$here/../openttd/build/openttd}
export XDG_DATA_HOME="$dir/data" XDG_CONFIG_HOME="$dir/config"
data="$dir/data/openttd"
mkdir -p "$data/game" "$data/scripts" "$data/baseset" "$dir/config/openttd"
cfg="$dir/openttd.cfg"

# XDG を lab 内に閉じ込めると、システムのグラフィック/音セットが見えなくなる。
# OpenGFX など既定の baseset を lab のデータdirから参照させる（無いとサーバも起動しない）。
sys_baseset=${SYS_BASESET:-/usr/share/games/openttd/baseset}
if [ -d "$sys_baseset" ]; then
  for b in "$sys_baseset"/opengfx "$sys_baseset"/opensfx "$sys_baseset"/openmsx \
           "$sys_baseset"/orig_*.ob? "$sys_baseset"/*.grf; do
    [ -e "$b" ] && ln -sfn "$b" "$data/baseset/$(basename "$b")"
  done
fi

case $mode in
server)
  if [ ! -e "$cfg" ]; then
    cat > "$cfg" <<CFG
[network]
server_name = tomoe-lab
server_game_type = local
min_active_clients = 0
server_admin_port = 3991

[game_creation]
map_x = 7
map_y = 7

[game_scripts]
$( [ "${GS:-0}" = 1 ] && echo "TomoeGift = \"${GIFT:-company=1,amount=100000,interval=3,disguise=1}\"" || echo "none =" )
CFG
  fi
  ln -sfn "$here/01_gamescript/tomoe_gift" "$data/game/tomoe_gift"
  cd "$dir"
  # ⑦: GAME が指定されたら新規生成でなくそのセーブを読み込んで起動する
  if [ -n "${GAME:-}" ]; then
    exec "$openttd" -D "127.0.0.1:$port" -c "$cfg" -d desync=1,script=4,net=1 -g "$GAME" "$@"
  fi
  exec "$openttd" -D "127.0.0.1:$port" -c "$cfg" -d desync=1,script=4,net=1 "$@"
  ;;
client)
  company=$1
  [ -e "$cfg" ] || printf '[network]\nclient_name = %s\n' "$(basename "$dir")" > "$cfg"
  printf '[network]\nclient_name = %s\n' "$(basename "$dir")" > "$dir/private.cfg"
  # クライアントから見た会社の資金を、毎月 client-view.log に書く
  echo 'script client-view.log
exec scripts/watch.scr' > "$data/scripts/on_client.scr"
  echo 'getdate
companies
schedule on-next-calendar-month scripts/watch.scr' > "$data/scripts/watch.scr"
  cd "$dir"
  # null ドライバは待たずに回り、SYNC の受信より先に frame を進めて同期検査を飛ばすので使わない
  SDL_VIDEODRIVER=dummy exec "$openttd" -v sdl -s null -m null -c "$cfg" -d desync=1,net=2 -n "127.0.0.1:$port#$company"
  ;;
watch)
  # 画面ありの観戦クライアント。会社は持たず（255）眺めるだけ。
  # build/openttd は OPTION_BOT=ON なので bridge が brain(127.0.0.1:7777) に繋ぎに行くが、
  # brain は接続を1本ずつ逐次処理するため、bot を処理中は2本目（この観戦）を受け付けない
  # → 観戦クライアントは CMD を受け取らず何もしない。必ず bot（client）を動かした後に起動すること。
  # 長時間眺めるなら OPTION_BOT=OFF の別ビルドを使うのが確実（送信バッファがいつか埋まるため）。
  printf '[network]\nclient_name = watch-%s\n' "$(basename "$dir")" > "$cfg"
  cd "$dir"
  exec "$openttd" -c "$cfg" -n "127.0.0.1:$port#255"
  ;;
esac
