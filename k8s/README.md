# 実習2 発展B のクラスタ構成

置き場の分け方（2026-12-06 に決定）:

| 置くもの | 置き場 | 仕組み |
|---|---|---|
| 共有の置き場（NFS） | m720q の SSD `/srv/nfs/k8s` | `homelab/nfs.yml` + csi-driver-nfs + `sc-nfs.yaml`（StorageClass `nfs-csi`） |
| イメージのレジストリ | m720q の SSD（local-path） | `registry.yaml`（`192.168.0.14:30500`、HTTP） |
| OpenTTD のログ | z440-2 の HDD `/mnt/hdd/local-path` | `homelab/hdd-storage.yml` + `local-path/`（nodePathMap）+ `openttd-data.yaml` |

常時動いているのは m720q だけなので、共有のものは m720q に置く。z440 は `homelab down` で落とすことがある。

## 適用の順番と状態

| # | やること | 状態 |
|---|---|---|
| 1 | `ansible-playbook nfs.yml --limit m720q`（homelab） | 済（2026-12-06） |
| 2 | `ansible-playbook containerd-registry.yml --limit m720q`（homelab） | 済（m720q のみ） |
| 3 | `kubectl apply -k k8s/local-path`（local-path-provisioner v0.0.38） | 済 |
| 4 | csi-driver-nfs（helm、m720q で実行） | 済（チャート 4.13.6） |
| 5 | `kubectl apply -f k8s/sc-nfs.yaml` | 済 |
| 6 | `kubectl apply -f k8s/registry.yaml` | 済 |
| 7 | gaming と z440-2 の containerd、nfs-common | **未**（下記） |
| 8 | z440-2 の HDD のマウント | **未**（下記） |
| 9 | gaming に podman | **未**（下記） |
| 10 | `kubectl apply -f k8s/openttd-data.yaml` | **未**（8 のあと。GameServer と一緒に） |

csi-driver-nfs を入れたコマンド:

```bash
ssh m720q
helm repo add csi-driver-nfs https://raw.githubusercontent.com/kubernetes-csi/csi-driver-nfs/master/charts
helm install csi-driver-nfs csi-driver-nfs/csi-driver-nfs --version 4.13.6 -n kube-system
```

## 残りの手順（homelab で実行）

```bash
cd ~/workspace/homelab

# z440-2 を起こす
scripts/wol-wake.sh z440-2

# 7. gaming と z440-2 の containerd（レジストリ）と nfs-common
ansible-playbook containerd-registry.yml -K --limit gaming,z440-2
ansible-playbook nfs.yml -K --limit workers

# 8. z440-2 の HDD（既存のファイルシステムをマウントするだけ。フォーマットはしない）
ssh z440-2 sudo blkid                         # HDD の UUID と TYPE を確認
ansible-playbook hdd-storage.yml -e hdd_uuid=<UUID>   # ext4 以外なら -e hdd_fstype=xfs など

# 9. gaming に podman
ansible-playbook container-build.yml -K
```

## 確認したこと（2026-12-06）

- nfs-csi の PVC が Bound になり、m720q の `/srv/nfs/k8s/pvc-*` ができた。gaming の Pod から uid 1000 で書けた（`nfs4`、`vers=4.1`、`hard`）。PVC を消すとディレクトリも消えた。
- m720q で `192.168.0.14:30500/busybox:smoke` を kubelet が pull できた（containerd の certs.d 設定が効いている）。
  このタグは試験用にレジストリに残っている（registry:2 は既定で削除できない）。

## 注意

- z440-2 が NotReady の間、`csi-nfs-node` の z440-2 の Pod は Pending のまま。z440-2 が起きれば動く。
- `openttd-data.yaml` は、z440-2 の HDD をマウントしてから作る。先に作ると `/mnt/hdd/local-path` が SSD 側に作られる。
- `storage-test.yaml` は drain の実験用。`storageClassName` を `local-path` と `nfs-csi` で差し替えて使う。
