# 実習3：GPU の描画を自分で書いて、実物と見比べる

## この実習で得るもの

GPU が1フレームの絵を作るまでに何を計算しているかを、3つの段階で理解します。

1. 描画の処理を、GPU を使わずに自分で書く
2. 実物のアプリの1フレームを取り込んで、同じ処理を見つける
3. シェーダのコンパイルとキャッシュの仕組みを読み、「みんなで共有できる計算」がどこにあるかを考える

- 所要時間：8〜10時間（第1部 5時間、第2部 1.5時間、第3部 2時間）
- 必要なもの：C++ のコンパイラと CMake
- 使うマシン：gaming 1台（[00_home-lab.md](00_home-lab.md)）。GPU が2つ（RTX 4060 Ti と、CPU 内蔵の Radeon）あり、画面もつながっています。この実習はマシンを増やすより、1台の中で2つの GPU を比べるほうが多くのことが分かります

## 第1部：描画を自分で書く（tinyrenderer）

### 教材

- [講義ノート](https://haqr.eu/tinyrenderer/)
- [リポジトリ](https://github.com/ssloy/tinyrenderer)

GPU がやっている描画処理を、ライブラリなしの C++ 約500行で書く教材です。GPU 用のプログラムの書き方ではなく、GPU の中で何が起きているかを教えるものです。

### 手順1：完成品を動かす（10分）

```bash
git clone https://github.com/ssloy/tinyrenderer.git
cd tinyrenderer
cmake -Bbuild -DCMAKE_BUILD_TYPE=Release
cmake --build build -j
build/tinyrenderer obj/diablo3_pose/diablo3_pose.obj obj/floor.obj
```

`framebuffer.tga` に画像が出ます。こちらで試したところ、ビルドは通り、実行は約0.1秒で終わりました。TGA が開けない場合は ImageMagick で変換します。

```bash
convert framebuffer.tga framebuffer.png
```

### 手順2：講義ノートに沿って、ゼロから自分で書く（4〜5時間）

完成品を写すのではなく、空のディレクトリから始めてください。画像の書き出しに使う `tgaimage.h` と `tgaimage.cpp` だけはリポジトリから借ります。

| 回 | 内容 | 終わったら答える問い |
|---|---|---|
| [Bresenham’s line drawing algorithm](https://haqr.eu/tinyrenderer/bresenham/) | 線を引く | 画面は何の配列ですか。 |
| [Triangle rasterization](https://haqr.eu/tinyrenderer/rasterization/) | 三角形を塗る | 三角形の中にある画素を、どうやって決めますか。 |
| [Primer on barycentric coordinates](https://haqr.eu/tinyrenderer/barycentric/) | 重心座標 | 頂点にしかない値（色など）を、画素ごとの値にするにはどうしますか。 |
| [Hidden faces removal](https://haqr.eu/tinyrenderer/z-buffer/) | 深度バッファ | 手前の面だけを描くために、画素ごとに何を覚えますか。 |
| [Better camera handling](https://haqr.eu/tinyrenderer/camera/) | カメラと座標変換 | 3次元の点が画面の画素になるまでに、何回の変換を通りますか。 |
| [Shading](https://haqr.eu/tinyrenderer/shading/) | シェーダ | 頂点ごとに1回動く処理と、画素ごとに1回動く処理は、それぞれ何を計算しますか。 |

時間が足りない場合は、深度バッファの回までで止めて、Shading の回は読むだけにしてください。

### 手順3：完成品のコードで「シェーダ」を確認する（30分）

リポジトリの `our_gl.h` と `main.cpp` を読みます。

- `IShader` には `fragment` という関数があり、`main.cpp` の `PhongShader` はこれに加えて `vertex` を持っています。
- `rasterize` は、三角形とシェーダを受け取って画像に描き込みます。

次のことを確かめてください。

1. `vertex` は1フレームで何回呼ばれますか。`fragment` は何回呼ばれますか。
2. `rasterize` の中で、どの画素を塗るかを決めているのはどこですか。
3. この2つの関数を差し替えるだけで、見た目（質感、影、輪郭線）を変えられるのはなぜですか。

ここまでで「シェーダとは、頂点ごと・画素ごとに実行される小さなプログラム」と言えるようになります。実物の GPU では、この小さなプログラムを GPU 用の機械語に変換する必要があります。それが第3部で扱う「シェーダのコンパイル」です。

## 第2部：実物の1フレームを見る（RenderDoc）

### 教材

- [RenderDoc の Quick Start](https://renderdoc.org/docs/getting_started/quick_start.html)

### 手順

1. RenderDoc を入れます。Linux での実行ファイル名は `qrenderdoc` です。
2. Vulkan か OpenGL で動くアプリを1つ用意します。gaming には `vkcube`（回る立方体を描くだけの Vulkan のサンプル）がすでに入っています。描画命令がごく少ないので、最初の1本に向いています。慣れたら、Quick Start が例にしている Sascha Willems の Vulkan サンプルや、手元のゲームに進んでください。
3. RenderDoc の「Launch Application」からアプリを起動し、F12 で1フレームを取り込みます。
4. 取り込んだフレームを開き、次を探してください。
   - 描画命令の一覧。1フレームに何個ありますか。
   - 1つの描画命令を選んだときに見える、入力の頂点データと、使われているシェーダ
   - 描画命令を1つずつ進めたとき、画面が少しずつ出来上がっていく様子
   - 深度バッファの中身
5. （任意）同じアプリを、もう一方の GPU で動かして取り込みます。`vkcube` なら、引数に `--gpu_number 0`（RTX 4060 Ti）か `--gpu_number 1`（Radeon）を渡して GPU を選べます。描画命令の列とシェーダは同じで、どこが違うかを見比べてください。

### 確認の問い

1. 第1部で自分が書いた処理（座標変換、三角形を塗る、深度の比較、シェーダの実行）は、RenderDoc の画面のどこに対応していますか。
2. 1フレームで使われているシェーダは何種類ありますか。描画命令の数と比べてどうですか。
3. 描画命令を出しているのは CPU 側のプログラムです。CPU 側が毎フレームやっている仕事は何ですか。

## 第3部：シェーダのコンパイルとキャッシュを読む

### 教材

- [Unreal Engine 公式ブログ "Game engines and shader stuttering"](https://www.unrealengine.com/en-US/tech-blog/game-engines-and-shader-stuttering-unreal-engines-solution-to-the-problem)（必須、1時間）
- [Unreal Engine 公式ドキュメント "Avoiding runtime shader compilation"](https://dev.epicgames.com/documentation/unreal-engine/avoiding-runtime-shader-compilation-in-unreal-engine)（必須、30分）
- [Valve Fossilize の README](https://github.com/ValveSoftware/Fossilize)（30分）
- [Fabian Giesen "A trip through the Graphics Pipeline 2011"](https://fgiesen.wordpress.com/2011/07/09/a-trip-through-the-graphics-pipeline-2011-index/)（辞書として。アプリからドライバ、GPU までの流れで分からない箇所が出たら引きます）

### 確認の問い

1. PSO（Pipeline State Object）とは何で、シェーダと何が違いますか。
2. シェーダのコンパイルが描画の直前に起きると、なぜ画面が一瞬止まるのですか。
3. コンパイルした結果は、GPU の系統やドライバが違うと使い回せません。なぜですか。
4. Unreal Engine のドキュメントは、事前にコンパイルを済ませる方法を3つ挙げています。それぞれ「いつ」「誰の計算機で」コンパイルが行われますか。
5. Fossilize が記録して配るのは、コンパイル済みの結果ですか、それともコンパイルに必要な情報ですか。その選び方には、どんな利点がありますか。

### 自分で確かめる：2つの GPU でキャッシュを比べる（30分）

問い3の「GPU やドライバが違うと使い回せない」を、gaming の中で確かめます。

まず、Vulkan から見える装置と、それぞれの `pipelineCacheUUID` を出します。

```bash
vulkaninfo --summary
vulkaninfo | grep pipelineCacheUUID
```

こちらで12月5日に見たところ、装置は3つでした。

| 番号 | 装置 | ドライバ | pipelineCacheUUID |
|---|---|---|---|
| 0 | RTX 4060 Ti | NVIDIA 595.112.07 | `0af9bd6a-0f97-5295-eeae-0f83f60a14f8` |
| 1 | Radeon（CPU 内蔵） | RADV（Mesa 26.2.4） | `af8e72e8-70b8-04ee-d300-4620025917c1` |
| 2 | llvmpipe（CPU で描く） | Mesa 26.2.4 | `32362e32-2e34-2d31-7562-756e7475317e` |

Vulkan のパイプラインキャッシュは、先頭に vendorID、deviceID、pipelineCacheUUID を書き込んでおく決まりです（仕様の `VkPipelineCacheHeaderVersionOne`）。ドライバは、この3つが自分と合わないキャッシュを使いません。

次に、`vkcube` をそれぞれの GPU で動かし、ドライバがキャッシュをどこに置くかを見ます（こちらでは画面を操作できないため、この部分は未確認です）。

```bash
vkcube --gpu_number 0 --c 300
vkcube --gpu_number 1 --c 300
ls -la ~/.cache/nvidia ~/.cache/mesa_shader_cache
```

考えること：

- 2つの GPU のキャッシュは、どこに、どう分かれて保存されましたか。
- llvmpipe の UUID を、16進のまま ASCII の文字として読むと何になりますか。UUID が何から作られているかの手がかりになります。
- では、ドライバを更新すると UUID はどうなりそうですか。そのとき、手元のキャッシュはどうなりますか。`apt` でドライバが更新される前後に UUID を記録して確かめてください。

Steam を入れた場合は、シェーダの事前キャッシュのファイルも見てください（12月5日の時点では、gaming に Steam は入っていません）。ゲームごとの大きさを調べると、どれくらいの量の計算結果が配られているかが分かります。Fossilize の記録と、ドライバごとのキャッシュが別々のディレクトリに分かれているかも見てください。

```bash
du -sh ~/.steam/steam/steamapps/shadercache/* 2>/dev/null | sort -h | tail
```

Steam の入れ方によって場所が違うことがあります。

## まとめ：構想の地図を描き直す

この実習の目的は、次の問いに自分の言葉で答えることです。それぞれ3行以内で書いてください。

1. **毎フレームの描画**を、ほかのプレイヤーの GPU に分担してもらうことは現実的ですか。視点ごとに結果が違うこと、1フレームに使える時間が短いことを踏まえて答えてください。
2. **シェーダのコンパイル結果**を、プレイヤー同士で共有することは現実的ですか。問い3と問い5、それに gaming の2つの GPU で確かめたことを踏まえて、「誰と誰の間でなら共有できるか」まで答えてください。
3. 信用できない相手から受け取ったコンパイル済みのデータを、自分の GPU ドライバに読み込ませるとき、どんな危険がありますか。受け取った側が、中身が正しいことを確かめる方法はありますか。
4. 描画に関わる計算のうち、「同じ結果を多くの人が必要とするのに、各自が個別に計算しているもの」は、シェーダのコンパイルのほかに何がありますか。

4つの答えが、「ゲームの計算の地図」の描画の行と事前計算の行を、仮説から自分の判断に置き換えたものになります。

## 一緒に進める場合

- 第1部は、こちらでも同じコードを動かして、各回の出力画像を見比べられます。書いたコードと出力画像を貼ってください。
- 第2部は手元の画面が必要です。取り込んだフレームの画面を貼っていただければ、どこを見ればよいかを一緒に確かめます。
- 第3部の問いは、答えを書いて貼っていただければ、合っているかを確認します。
