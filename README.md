# Radgin（ラジン）

Go + Gio で作った C++ 競プロ用デスクトップエディタ。UI は HTML / ブラウザを使わず、エディタ部分も含めてすべて Go で描画。

## 2 つのモード
左上のロゴを押すと切り替え（同じメニューに「バージョン情報」）。
- **競プロモード** — 1 つの C++ ファイル + テスト・問題文・ストレステスト・図示などの右パネル（下の「機能」）
- **汎用モード** — 左にフォルダツリー、ファイルをタブで複数開く普段使いのエディタ
  - 色分け: C / C++ / C# / Go / Python / JavaScript / TypeScript / Java / Rust / HTML / XML / CSS / JSON / YAML / TOML / Markdown / シェル / PowerShell / バッチ / SQL（言語ごとの表で自前処理、常駐プロセスなし）
  - C / C++ は競プロモードと同じ補完・ホバー・引数ヒント
  - Python / JavaScript / TypeScript は内蔵エンジン（`sense/`、常駐プロセスなし）で補完と Lint。補完はスコープを考えたファイル内の名前、標準ライブラリの辞書（Python: math・itertools・collections・heapq・bisect・sortedcontainers・numpy など、JS: Math・Array・Map・`require("fs")` など）、`x.` で型に合ったメンバ（`q = deque()` → `q.popleft`、`input().split()` → list、`self.` → クラスの属性とメソッド）。Lint は括弧の対応ミス・文字列の閉じ忘れ（赤）、Python の未定義の名前・未使用の import と変数、JS の未使用の変数（黄）。手を止めて 0.4 秒でチェック（設定の「入力中にエラー・警告を表示」で OFF 可）。Notebook のセルは括弧と文字列だけ
  - Go / Rust / Java / C# / Kotlin は同じエンジンでファイル内の名前を補完し、括弧の対応ミス・文字列の閉じ忘れを表示。他の言語はキーワードと文書中の単語で補完
  - 外部チェッカー（入っていれば自動で使う）: 下の表のツールが PATH にあれば、一瞬だけ実行して正確なエラー・警告を出す（終わればプロセスは消えるので、待機中のメモリは 0）。標準入力で読むものは手を止めて 0.5 秒後、ファイルを読むものは保存したときに動く。メッセージの頭にツール名が付く。Ruff・oxlint・deno lint が動いているファイルでは、内蔵の黄色い警告（未使用・未定義）はそちらに任せる。同じ組で最初に見つかった 1 つを使う

    | 言語 | ツール（左から順に探す） |
    |---|---|
    | Python | Ruff → Python 本体（`compile` で文法だけ。Microsoft Store の偽の python は飛ばす） |
    | Go | gofmt（入力中・文法）と go build（保存時・型エラーまで。テストファイルは go vet） |
    | Rust | cargo check（Cargo.toml がある時）→ rustc |
    | C / C++ | 設定のコンパイラで `-fsyntax-only`（PCH とファイルのフォルダの `-I` 付き） |
    | JavaScript / TypeScript | oxlint → deno lint → node `--check`（JS のみ） |
    | シェル | ShellCheck |

    設定の「外部チェッカー（JSON）」で表に足したり置き換えたりできる（その拡張子は内蔵の表を使わない）。`{"ext": ["lua"], "cmd": "luacheck", "args": ["--formatter", "plain", "-"], "stdin": true}` のように書く。`args` の `${file}` はファイルのパス、`${dir}` はフォルダ。`stdin` が true なら入力中、false なら保存時に動く。出力は `ファイル:行:列: メッセージ` の形を読む（違う形なら `pattern` に `line` `col` `sev` `msg` の名前付きグループを持つ正規表現）。`severity` は重さが書かれていない時の扱い（既定 warning）、`names: true` で内蔵の警告を止める。`"cmd": ""` でその拡張子の内蔵チェッカーを止める
  - 言語サーバー（任意・初期状態は OFF）: 設定の「言語サーバー」で使う言語だけ ON にすると、その言語のファイルを開いた時だけサーバーを起動し、定義へ移動（F12・Ctrl+クリック・右クリック。Alt+← で戻る）、型に基づく正確な補完、マウスを乗せた時の説明、エラー・警告（頭にサーバー名）を使える。同じプロジェクトのタブは 1 つのサーバーを共有し、3 分使わないと止まり（次の編集で再開）、最後のタブを閉じると終わる。動いている間は 1 つで数百 MB 使うので、要る言語だけ ON に。ステータスバーにサーバー名と状態（起動中・休止中）が出る。同じ組で最初に見つかった 1 つを使う

    | 言語 | サーバー（左から順に探す） |
    |---|---|
    | Python | pyright → basedpyright → pylsp（スタイル警告は切る） → jedi-language-server |
    | Go | gopls |
    | Rust | rust-analyzer |
    | JavaScript / TypeScript | typescript-language-server → deno lsp |
    | C / C++ | clangd（バックグラウンドの索引なし。プロジェクト外のファイルは C++ なら設定のフラグの `-std` `-D` `-I` で解析） |
    | Java | jdtls（Java 21 以上が必要。プロジェクトごとの作業フォルダはユーザーのキャッシュフォルダの `radgin\jdtls` に作る） |

    サーバーはファイルのプロジェクトのフォルダで動く（上へたどって `go.mod` `Cargo.toml` `pyproject.toml` `package.json` `compile_commands.json` などがあるフォルダ。なければファイルのフォルダ。ホームフォルダやドライブの直下は使わない）。設定の「言語サーバーの追加（JSON）」に書いたものは ON/OFF に関係なく使い、その拡張子は内蔵の表を使わない: `{"ext": ["lua"], "cmd": "lua-language-server"}` のように書く。ほかに `name`、`args`、`languageId`、`root`（プロジェクトの目印のファイル）、`initializationOptions`、`settings`（サーバーからの設定の問い合わせに答える内容）。`"cmd": ""` でその拡張子にはサーバーを使わない
  - タブはドラッグで並べ替え: 掴んだタブがマウスに付いてきて、入る場所が明るい枠で表示される。離すとそこへ移動、Esc で取りやめ。タブが多い時はホイールで横に送れ、端へ持っていくと自動でスクロール
  - プロジェクトの実行・ビルド・新規作成（汎用モード）: Ctrl+F5 は、開いているファイルの上の階層に `.csproj`（C#）・`pom.xml`（Maven）・`build.gradle`（Gradle）があれば、そのプロジェクトを `dotnet run`・`mvn exec:java`・`gradle run` で実行（`mvnw.cmd`・`gradlew.bat` があればそちらを使う）。「実行」→「プロジェクトをビルド」は `dotnet build`・`mvn package`・`gradle build`。プロジェクトのない `.cs` は 1 ファイルだけで実行（.NET 10 SDK なら `dotnet run File.cs`、それより古い SDK では一時フォルダに作った `.csproj` でそのファイルだけをビルド）。.NET のランタイムだけで SDK が入っていないときは、その旨を表示。「ファイル」→「新規プロジェクト…」で、C# コンソール・Java (Maven)・Java (Gradle) の雛形を、開いているフォルダの下に作る（`dotnet new` や archetype は使わず、ファイルを直接書くので、ツールが無くても一瞬。Java の版は PATH にある JDK に合わせる）
  - import の自動追加（全言語）: 補完を確定したとき、まだ読み込まれていないライブラリの名前なら、ファイルの先頭に足す。C/C++ は `#include`（`std::vector` を確定すると `<vector>`。`using namespace std;` があれば `vector` だけでも。`<bits/stdc++.h>` や同じヘッダーがあれば足さない）、Python は `import` / `from … import`、Java は `import`、Go は `import`、Rust は `use`、C# は `using`、JavaScript・TypeScript は `require` / `import`。補完を確定した 1 回の取り消しで、名前と import が一緒に戻る。Python・Go・JS/TS は、まだ読み込んでいないモジュール名（`deq` → `deque`、`str` → `strings`）も補完に出す。すでに打ってしまった名前は、カーソルを置いて Ctrl+.（クイック フィックス）で足せる。設定の「import の自動追加」で OFF にできる
  - フォルダを開くと、今のタブを閉じて、そのフォルダで最後に開いていたファイルを開き直す（保存していないタブは残す。覚えるのはファイルの一覧と見ていたタブだけで、40 フォルダまで）
  - コードの折りたたみ（全言語）: 行頭の矢印（またはカーソルのある行で Ctrl+Shift+[）で、インデントの深いブロック（`{ }` も Python も YAML も）を 1 行にたたむ。たたんだ行は「…」の印になり、押すと開く。Ctrl+Shift+] で開く。表示 > すべて折りたたむ / すべて展開する。たたんだ中にカーソルが入る検索・ジャンプ・編集では自動で開く。ファイルの中身は変わらない
  - 参照の検索（Shift+F12）: カーソルの名前（選択があればその文字列）を、開いているフォルダー全体から単語単位で探して、検索パネルに出す。検索パネルには「単語単位（ab）」の切り替えも付いた
  - ドキュメントの整形（Shift+Alt+F）と保存時の整形（設定）: Go と JSON は Radgin の中で、C/C++・Java・C# は clang-format、Python は ruff か black、Rust は rustfmt、JS/TS・CSS・HTML・Markdown・YAML は prettier が PATH にあれば使う。変わったところだけを 1 回の取り消しで反映し、カーソルは同じ文字の位置に残る。保存時の整形は Ctrl+S のときだけ（自動保存では整形しない）
  - スティッキー スクロール: スクロールで見えなくなったクラス・関数・ループなどの先頭の行を、エディターの上端に最大 3 行まで構文の色付きで固定する。クリックでその行へ移動。設定でオフにできる
  - tasks.json（Ctrl+Shift+B でビルドタスク、「タスクを実行…」で選択）と launch.json（F5 に引数・作業フォルダー・環境変数を足す。「起動構成を選ぶ」で切り替え）: VS Code の `.vscode/` のファイルをそのまま読む。`${workspaceFolder}`・`${file}`・`${fileBasenameNoExtension}` などの変数、`dependsOn`、`windows` の上書き、npm タスクに対応。ファイルがなければ雛形を作って開く
  - 複数フォルダーのワークスペース: 「ワークスペースにフォルダーを追加…」で、エクスプローラーにフォルダーが最上位の行として並ぶ（右クリックで外せる）。検索と Ctrl+P は全部のフォルダーが対象。`.code-workspace`（VS Code と同じ形式）に保存でき、ファイルとして開くとフォルダーが復元される。ターミナル・git・アウトライン・tasks/launch は最初のフォルダーを使う
  - 配列のメモリ見積もり（全言語）: 配列の変数にマウスを乗せると消費メモリを表示。Python（`[0] * N`・内包表記・numpy・bytearray）、Go（`make`・`[N]int`）、Rust（`vec![…; n]`・`[0u8; N]`）、Java・C#（`new long[n][m]`・`new int[n, m]`）、JavaScript・TypeScript（`new Array(n).fill(0)`・`Array.from`・型付き配列）、C / C++。ファイル内の定数（`N = 2 * 10**5 + 5` など）も計算し、入力で決まる大きさは式のまま表示。`[[0] * m] * n` のように全部の行が同じリストになる書き方は警告
  - エラーの波線にマウスを乗せると原因を表示。説明の上にマウスを置けば消えず、文字を選んで Ctrl+C か「コピー」ボタンでコピーできる（説明をクリックすると、コードをクリックするまで開いたまま）
  - 改行コード（LF / CRLF）と BOM は開いたときのまま保存。文字コードは UTF-8（BOM あり・なし）と Shift_JIS。UTF-8 でないファイルは Shift_JIS として開き、そのまま Shift_JIS で保存する。今の文字コードはステータスバーに出て、「ファイル > 文字コード…」で別の文字コードで開き直す・保存できる（Shift_JIS にない文字があると保存しない。`gen_encoding.go`）。バイナリは開かない。50MB 超は色分けなし。64MB 超（8GB まで）は中身をメモリに読み込まずに開く（1GB のログで約 70MB、入力・保存・元に戻すも可。検索はカーソルの前後 5 万行）
  - 左端のアクティビティバー（VS Code と同じ）でサイドバーを「エクスプローラー」「実行とデバッグ」に切り替え。表示中のものをもう一度押すとサイドバーを隠す。下の歯車で設定
  - 自動保存（「ファイル」→「自動保存」、または設定）: 変更して 1 秒たつと保存。名前の付いたファイルのみ（8MB 超は Ctrl+S で）。競プロモードのコードも開いたファイルに保存
  - 未保存の変更は終了しても残る（次回起動時にそのまま復元）
  - エクスプローラーからドラッグ＆ドロップ: ファイルはタブで開く、フォルダは左のツリーに開く。左のツリーに落とすと、そのフォルダにコピーか移動（毎回選べる）。競プロモードでは 1 ファイルをコードとして開く
  - Ctrl+N 新規 / Ctrl+O 開く / Ctrl+Shift+O フォルダを開く / Ctrl+S 保存 / Ctrl+Shift+S 名前を付けて保存 / Ctrl+W 閉じる / Ctrl+Tab 切り替え / Ctrl+F 検索

## 機能
- **ビルド & 実行** — g++ でコンパイル（同じコードはキャッシュ）、カスタム入力で実行。TLE / RE（スタックオーバーフロー・配列外参照等）を判定
- **サンプル自動テスト** — 全ケース並列実行、AC / WA / TLE / RE 判定、小数は 1e-6 誤差許容。実行時間とメモリ使用量（ピーク）を表示し、メモリ制限を超えたら警告。WA は実際の出力と期待出力を行ごとに並べて表示
- **AtCoder 問題文・サンプル取得** — URL か `abc300a` のような ID で取得。`abc001` のようにコンテスト名だけ入れると問題一覧から選べる。問題文は「問題」タブに表示（数式も読みやすく変換）。時間制限も自動設定。開始前のコンテストは開始時刻まで待って自動で取得。開催中のコンテストは設定の「AtCoder セッション」にブラウザの REVEL_SESSION を入れると取得できる
- **ストレステスト** — 生成プログラムが作るランダム入力で、解答と愚直解の出力を自動比較。不一致の入力はワンクリックでテストケースに追加
- **問題ごとのコード保存** — コード・テストケース・ストレステスト用プログラムを問題ごとに自動保存。問題を切り替えると前のコードがそのまま戻る。問題一覧で全テスト AC の問題に「✓ AC」
- **提出用コピー** — コードをクリップボードにコピーして提出ページを開く（提出は自分で）
- **コンテスト残り時間** — 開催中のコンテストの問題を開いていると、ツールバーに残り時間を表示
- **検索・置換** — Ctrl+F / Ctrl+H。大文字小文字の区別切替、すべて置換は1回で元に戻せる
- **ステップ実行デバッグ** — gdb/MI 連携。ブレークポイント、ステップオーバー/イン/アウト、続行、一時停止、
  ローカル変数（`vector` / `string` / `vector<vector<>>` を見やすく整形、変化した値を強調）、ウォッチ式、コールスタック
- **ブレークポイントの種類** — 行番号の横の点を、メニュー「実行」やコマンドパレットから「条件付きブレークポイント…」「ログポイント…」「ヒット回数…」に変えられる（条件は gdb・debugpy・Delve が判定、ログポイントは止まらずに `{式}` を埋めたメッセージを出して続行。Java の jdb は条件を持てないので、止まるたびにアダプターが式を評価し、偽・ヒット回数に満たない時は黙って再開する。ヒット回数の「5」は 5 回目以降。gdb・jdb・Delve は実機で確かめた。debugpy は未検証）。「関数ブレークポイント…」は関数名で止め、「例外で停止」は C++ の throw（gdb の catch throw。実機で確認）と Python の例外（debugpy の `raised`・`uncaught`。未検証）で止まる。競プロモードの条件は保存され、汎用モードの条件はそのセッションだけ
- **プロセスにアタッチ（Ctrl+Alt+P、メニュー「実行」）** — 種類（C/C++ は gdb、Go は Delve）を選び、実行中のプロセス一覧（名前・PID で絞り込み）から選ぶと、通常のデバッグと同じようにブレークポイント・一時停止・ステップ・変数が使える。Shift+F5 は相手を終了させずに切り離す（gdb の detach、Delve は terminate しない）。対象にデバッグ情報（-g）が要る。Python（debugpy）と Java は未対応（debugpy は対象側に debugpy が要り、確かめられないため）
- **移動・問題・検索の補助（汎用モード中心）** — Alt+→（Alt+← の逆）、最後の編集位置へ（Ctrl+K Q）、Alt+F8 / Shift+Alt+F8 で次・前の問題へ、Ctrl+Shift+M で問題パネル（開いているファイルの診断を一覧）、ステータスバーにエラーと警告の数。Ctrl+T でフォルダー内の関数・クラスを探して開く（探すときに読むだけで常駐しない。パレットを閉じると捨てる）、「タスク一覧（TODO・FIXME）」はフォルダー全体の検索を使う
- **エディターの見た目と操作** — 括弧の入れ子を 3 色に塗り分け、インデント ガイド（縦線）、定義の行の右端に「N 個の参照」（押すと参照の一覧。どれも設定でオフにできる）。Shift+Alt+→/← で選択範囲を単語→括弧の中→括弧ごと→行→全体と広げ・縮める。Zen モード（Ctrl+K Z、Esc で戻る）、エディターを中央に寄せる、Ctrl+ホイール・Ctrl+「+」/ Ctrl+「-」でズーム（文字の大きさを変えて保存。ステータスバーに % を表示）
- **ローカル履歴・一括操作** — 保存のたびに版を残し（1 ファイル 40 件・60 日・1 MB まで、キャッシュに保存）、「ローカル履歴…」で差分を見たり戻したりできる。フォルダー全体の置換は、置換前の内容を残しておいて「最後の一括置換を元に戻す」で戻せる（置換のあとに変えたファイルは触らない）。「コードの整理」は、使われていない import（Python・Go・Java の安全な範囲）と行末の空白を消して整形まで一度にする。C# では DLL の名前空間と型を一覧して定義を開く「型ブラウザー」
- **入力補完（内蔵・常駐プロセスなし）** — 標準ライブラリの全シンボル表（約 2000 の関数・クラス、主要コンテナ 30 種の全メンバ）を exe に埋め込み済み。`.` / `->` で STL・自作 struct のメンバを型付きで表示（`g[0][1].`、`it->`、range-for、`lower_bound(...)` / `max(a, b)` / `make_pair` の結果、`vector<int>::iterator` も推論）。メソッドは引数欄つきで挿入、`sort` などの関数も同様
- **マウスを乗せると説明** — 変数なら型と構造体のメンバ一覧、関数ならシグネチャ（オーバーロード全部）、STL なら使い方・計算量・注意点（例: `set` に `lower_bound(s.begin(), …)` は O(N) になる）を表示
- **配列のメモリ見積もり** — 配列・`vector` の変数にマウスを乗せると消費メモリを表示（例: `int dp[5005][5005]` → 約 95.4 MB）。`const int N = 2e5 + 5;` や `#define` の定数、`vector<vector<ll>>(n, vector<ll>(m))` も計算。1 GB を超えると警告
- **mod の分数復元** — コードに 998244353 / 1e9+7 があるとき、テスト結果の出力（と期待出力）の大きな数を小さな分数に直して表示（`748683265 = 1/4`）。期待値・確率問題の WA を読みやすく
- **入力の図示（「図」タブ）** — サンプルかカスタム入力を自動判別して描画
  - グラフ:「N M」+ 辺（重み付きも可）、木:「N」+ N-1 辺 / 親の列。木は階層で、他は力学モデルで配置。頂点はドラッグで動かせる、有向表示、0/1-indexed 自動判定
  - グリッド:「H W」+ H 行の文字列・数値。壁・文字・数値の大小を色分け、マウス位置のマスの座標と中身を表示
  - 2 次元の点:「N」+「x y」。軸と番号つき、順に線で結んで多角形表示も可
- **引数ヒント** — `f(` の中では呼んでいる関数のシグネチャを表示し、今の引数を強調（オーバーロード数も表示）。Esc で隠す（補完の候補も Esc で閉じる）
- **入力中のエラー表示** — 手を止めると `g++ -fsyntax-only`（PCH 使用で 1 秒弱）でチェックして赤・黄の波線。終わればプロセスは消えるのでメモリを食わない（設定で OFF 可）
- **clangd 連携（任意・通常は不要）** — 設定で ON にすると補完とエラーを clangd に任せる。約 300MB 使う。3 分編集しないと自動で止まる
- **テンプレート & スニペット** — 新規作成でテンプレ挿入、`rep` `all` `vin` `uf` `dfs` などのスニペット（設定から JSON で編集）
- **高速ビルド** — `bits/stdc++.h` を起動時にバックグラウンドでプリコンパイル（通常用・デバッグ用の2種）。コンパイル部分が約2.8秒→約1秒に
- コンパイルエラーをエディタ上にマーク、状態の自動保存
- **省メモリ** — 別のウィンドウを使っている間や最小化中は、5 秒後に使っていないメモリを Windows に返す（タスクマネージャーの表示で約 85MB → 数 MB。戻ったときはすぐ元に戻る）
- 二重起動しない — もう一度起動すると、開いているウィンドウが前面に出る（開発用に `RADGIN_MULTI=1` で複数起動可）
- 独自のタイトルバー（VS Code 風の 1 段）— 新規・開く・保存・提出用コピーは「ファイル」メニューにまとめ、問題ボックスを中央に。デバッグ中だけステップ実行ボタンが出る。空いている所をドラッグで移動、ダブルクリックで最大化、画面端へのスナップも可
- **フォント変更** — 設定でコード用・UI 用のフォントを個別に指定（インストール済みフォントから候補表示、再起動不要）
- **設定画面** — VS Code 風で、上に検索、左に分類（よく使う・実行とデバッグ・エディター・エラーと補完・AtCoder・連携）、右に設定ごとの名前・説明・入力欄。初期値から変えた設定には左に琥珀色の線と「変更済み」
- **Discord 表示**（設定で OFF 可）— VS Code と同じ形: 言語のアイコン（右下に Radgin のロゴ）、「ファイル名 を編集中」、「ワークスペース: フォルダ名」、経過時間。言語のアイコンは vscord のアイコン集（MIT）を Discord が jsDelivr から取ってくる

## ショートカット
| キー | 動作 |
|---|---|
| F5 | 全テスト実行（デバッグ中は続行） |
| F6 | カスタム入力で実行 |
| F7 | ビルド |
| F8 | デバッグ開始 |
| F9 / 行番号クリック | ブレークポイント切替 |
| F10 / F11 / Shift+F11 | ステップオーバー / イン / アウト |
| Shift+F5 | デバッグ停止 |
| Ctrl+N / O / S | 新規 / 開く / 保存 |
| Ctrl+F / Ctrl+H | 検索 / 置換（F3 / Shift+F3 で次 / 前） |
| Ctrl+Shift+C | 提出用コピー |
| F12 / Ctrl+クリック | 定義へ移動（汎用モードで言語サーバーを使う時。Alt+← で戻る、Alt+→ で進む） |
| Alt+F8 / Shift+Alt+F8 | 次の問題 / 前の問題へ（F8 はデバッグ開始のまま） |
| Ctrl+Shift+M | 問題パネル |
| Ctrl+T | フォルダー内の関数・クラスへ移動 |
| Shift+Alt+→ / ← | 選択範囲を広げる / 縮める |
| Ctrl+K Z / Ctrl+K Q | Zen モード / 最後の編集位置へ |
| Ctrl+Alt+P | プロセスにアタッチ（汎用モード） |
| Ctrl+= / Ctrl+- / Ctrl+0 / Ctrl+ホイール | ズーム（文字の大きさ） |

## 必要なもの
- `g++` と `gdb` が PATH 上にあること（w64devkit / MSYS2 等）。設定画面でパス変更可

## ビルド
```
go build -ldflags "-s -w -H windowsgui" -o bin/radgin.exe ./app
go test ./...      # エディタ・バックエンドのテスト（NET=1 で AtCoder 取得も）
```

アイコンは `winres/genicon.go` が描いて、`app/rsrc_windows_amd64.syso` として exe に埋め込まれます（`go build` が自動で取り込む）。デザインを変えたら `go generate ./app` で作り直してください（`windres` が必要）。

## リリース

`app/version.go` の `appVersion`（と `winres/app.rc` の版。直したら `go generate ./app`）を上げて main に push すると、GitHub Actions（`.github/workflows/release.yml`）がテストとビルドをして、タグ `v<版>` と Release（`RadginSetup.exe` と `radgin.exe`）を作ります。版が変わっていない push ではビルドだけします。Radgin の更新確認（ヘルプ > 更新を確認）は、この Release の `RadginSetup.exe` を見ます。

インストーラー（`RadginSetup.exe`）は、すでに Radgin が入っていると「修復（またはこの版にする）・更新を確認・アンインストール」の選択画面を出す。インストールの選択肢は、スタートメニュー・デスクトップのショートカット・右クリックメニュー・「コードのファイルを Radgin で開けるようにする」。最後の項目は、Radgin を「このアプリで開く」と「既定のアプリ」の候補（C/C++・Python・Go・Rust・Java・C#・JS/TS・JSON・Markdown などの種類）に登録し、終わったあとに Windows の「既定のアプリ」の設定を開く。Windows の仕様で、既定にするのは設定の画面で本人が選ぶ（プログラムからは変えられない）。同じ登録は、本体のファイルメニュー「既定のアプリに設定…」からもできる（`winassoc/` をインストーラーと本体で共用）。

Windows 11 の右クリックメニューの最初の一覧に「Radgin で開く」を出す部品（`installer/shellext/`：DLL と署名付きの sparse パッケージ）は、自己署名の証明書 `CN=Radgin` で署名します。鍵は最初に一度だけ `installer\shellext\new-key.ps1` で作り、リポジトリの Secrets（`RADGIN_SIGN_PFX` と `RADGIN_SIGN_PASSWORD`）に入れます（`gh` が必要。PC には残りません）。鍵がないビルドでは、この部品は入らず、「その他のオプションを確認」の中だけに出ます。インストール時は、初回だけ証明書を信頼するための管理者の確認（UAC）が出ます。

補完用の標準ライブラリ表 `cxx/stddb.json.gz` は `go run cxx/gen/gen.go` で作り直せます（このときだけ clangd が必要。ユーザー側には不要）。

## ソースの構成

ルートには Go のコードを置かず、役割ごとのフォルダに分けています。画面（Gio）は `app/`、それ以外は UI に依存しないパッケージです。

| 場所 | 中身 |
|---|---|
| `app/` | アプリ本体（`package main`）。ファイル名の接頭辞で役割が分かります（下表） |
| `winassoc/` | 「このアプリで開く」と「既定のアプリ」への登録（インストーラーと本体が使う） |
| `installer/` | インストーラ・修復・更新・アンインストーラ（GUI。`installer/build.bat` で `bin/RadginSetup.exe` を作る）。`shellext/` は Windows 11 の右クリックメニュー用の DLL とパッケージ |
| `editor/` | コードエディタ部品（`editor.go` は公開する操作、描画と配置は `editor_layout.go`）：バッファ、編集、入力、補完、ホバー、検索、言語定義、巨大ファイル、アウトライン（`outline.go`）、名前の変更（`rename.go`）、マルチカーソル（`multi.go`）、ミニマップ（`minimap.go`）、折り返し（`wrap.go`）、コードの折りたたみ（`fold.go`・`fold_draw.go`）、スティッキー スクロール（`sticky.go`）、全体の差し替え（`format.go`）、import の自動追加（`autoimport.go`）、Markdown のライブ表示（`livemd.go`）、ブレークポイントの条件（`bpinfo.go`）、選択範囲の拡大縮小（`expand.go`）、問題の一覧と最後の編集位置（`problems.go`）、括弧の色分け・インデント ガイド・参照の数（`appearance.go`） |
| `theme/` | 色・描画ヘルパー・アイコン・フォント読み込み |
| `core/` | コンパイル・判定・AtCoder・gdb/MI デバッガ・設定・ファイルのメモリマップ・外部チェッカーの表と実行・言語サーバー（LSP）のクライアントとサーバーの表・計算量の目安（`complexity.go`）・難易度と苦手記録（`problems.go`）・スニペット集（`snippetlib.go`）・ドキュメントの整形（`format.go`）・ブレークポイントの条件とログポイントの書式（`bpspec.go`）・コードの整理（`cleanup.go`） |
| `cxx/` | C++ の補完・ホバー・シグネチャ用の解析 |
| `sense/` | C/C++ 以外の補完・ホバー・Lint（`imports.go` は全言語の import の追加）：字句解析、スコープと定義の解析、型の推定、標準ライブラリの辞書、ホバーの情報（`hover.go`）、配列のメモリ見積もり（`memory*.go`、言語ごとに分けてある）。言語ごとの解析は `brace*.go`（波括弧の言語）など。C# の DLL の中身を補完・ホバー・定義ジャンプに出す部分は `dotnet_*.go`（`meta` が DLL の読み取り、`index` が DLL ごとの索引、`section` が型を辞書の形にする処理、`msbuild`・`refs`・`proj` が .csproj と参照の解決、`native*` が DllImport の関数、`stub`・`doc` が定義の書き出しと XML の説明）、定義へ移動は `definition.go` |
| `term/` | 統合ターミナル：VT エミュレータと ConPTY |
| `jupyter/` | Jupyter カーネル（ZeroMQ）、`.ipynb` の読み書き、Python 環境の検出、リモートの Jupyter サーバー（`remote.go`、WebSocket は `ws.go`） |
| `dap/` | Debug Adapter Protocol：debugpy / Delve / gdb（MI→DAP 変換） / jdb（Java。`jdb.go` でテキスト→DAP 変換。javac -g でコンパイルし、JDWP で起動したプログラムに jdb を接続。条件・ヒット回数・ログポイントはアダプターが再現）、`attach.go` はプロセス一覧とアタッチの開始 |
| `rich/` | テキスト描画まわり |
| `third_party/` | 手を入れた外部ライブラリ（`go.mod` の `replace` で差し替え）：`typesetting`、`gio`（v0.10.3） |
| `winres/` | exe のアイコンとバージョン情報 |

`app/` の中：

| ファイル | 中身 |
|---|---|
| `main.go`, `ui.go`, `state.go`, `version.go` | 起動とメモリの解放（`RADGIN_MEMLOG=ファイル` で Go のメモリを記録）、ウィンドウ全体の描画とキー操作（ツールバー、本体、ステータスバーは `ui_toolbar.go`・`ui_body.go`・`ui_statusbar.go`）、保存される状態 |
| `ui_*.go` | 共通 UI：タイトルバー、メニューバー、ダイアログ、設定画面（`ui_settings.go`）、コマンドパレット（`ui_palette.go`）、検索バー、clangd・構文チェックの連携 |
| `cp_*.go` | 競プロモード：テスト・実行・デバッグパネル、問題取得、ストレステスト、提出、タイマー、可視化、難易度・解説・苦手記録・ACL 展開（`cp_extras.go`） |
| `gen_*.go` | 汎用モード：プロジェクトの検出と実行・ビルドのコマンド（`gen_project.go`）、プロジェクトのない C# の実行（`gen_dotnet_run.go`）、新規プロジェクトの雛形（`gen_newproject.go`）、タブとファイル、タブの列とドラッグ（`gen_tabstrip.go`）、バイナリエディタ（`gen_hex.go`）、PDF ビューア（`gen_pdf.go`、描画は Windows 標準の `Windows.Data.Pdf` を呼ぶ `sys_pdf_windows.go`）、jsonl・csv・safetensors・PyTorch・ONNX のビューア（`gen_dataview.go`、統計とグラフは `gen_datastats.go`、モデルは `ml_models.go`、構造の図は `ml_graph.go` と `ml_graphview.go`、学習ログのグラフは `ml_logchart.go`）、全体検索（`gen_search.go`、正規表現と置換は `gen_search_replace.go`）、アウトラインとパンくず（`gen_outline.go`）、Git（`gen_git.go`、ツリーは `gen_gitgraph.go`、ステージとコミットは `gen_gitcommit.go`）、差分ビューア（`gen_diffview.go`）、エディターの分割（`gen_split.go`）、Notebook の変数（`gen_notebook_vars.go`）、エクスプローラー、ターミナル（`gen_terminal.go`、下のパネルは `gen_panel.go`、ターミナル本体は `gen_termview.go`）、Jupyter Notebook（`gen_notebook.go`、カーネルは `gen_kernel.go`、キー操作は `gen_notebook_keys.go`）、実行とデバッグ、外部チェッカーと言語サーバーの連携、Markdown の表示（`gen_notebook_md.go`、.md の横プレビューは `gen_mdpreview.go`）、折りたたみ・参照の検索・整形の操作（`gen_fold.go`・`gen_refs.go`・`gen_format.go`）、tasks.json と launch.json（`gen_tasks.go`・`gen_launch.go`、変数は `gen_vars.go`）、複数フォルダーのワークスペース（`gen_workspace.go`）、ブレークポイントの条件・関数ブレークポイント・例外で停止（`gen_bpinfo.go`）、プロセスにアタッチ（`gen_attach.go`）、問題パネル・進む・最後の編集位置（`gen_problems.go`）、フォルダー内のシンボルとタスク一覧（`gen_wssym.go`）、ズーム・Zen・中央寄せ（`gen_view.go`）、ローカル履歴・一括置換の取り消し（`gen_history.go`）、コードの整理・C# の型ブラウザー（`gen_cleanup.go`） |
| `sys_*.go` | OS 依存の処理（`_windows` / `_other`）：ドラッグ＆ドロップ、ゴミ箱、二重起動防止、Discord、GPU の表示と履歴グラフ（`sys_gpu.go`）、PDF の描画（`sys_pdf_windows.go`）、SSH（`sys_ssh.go`）など |
| `assets/` | 埋め込むファイル（Seti アイコンフォント） |

### `third_party/gio` の変更点

Gio v0.10.3 からの変更は 3 ファイルだけです。Gio を新しい版に上げるときは、これを移してください。

- `internal/d3d11/d3d11_windows.go` — スワップチェーンをフリップ方式（`FLIP_DISCARD`、だめなら `FLIP_SEQUENTIAL`、どちらもだめなら元の方式）で作る。ウィンドウ大の画像のコピーがプロセス内に残らず、1920×1080 で数 MB〜10MB ほど省メモリ。`CreateRenderTargetViewSRGB` を追加
- `app/d3d11_windows.go` — フリップ方式のときは sRGB のビューで描く（色は元と同じ）
- `gesture/gesture.go` — `Scroll.Mods()` を追加（ホイールのときの修飾キー。Ctrl+ホイールのズームに使う）

## ファイルアイコン

フォルダ一覧のファイルアイコンは、VS Code 標準の Seti アイコン（MIT ライセンス、(c) 2014 Jesse Weed）を使っています。ライセンス全文は `app/assets/seti-LICENSE.txt` にあります。
