# Radgin の開発者向けメモ

ビルド、リリース、ソースの構成をまとめています。概要は [README](../README.md) にあります。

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

ルートには Go のコードもビルド用のスクリプトも置かず（ビルドは上の `go build` 1 行）、役割ごとのフォルダに分けています。画面（Gio）は `app/`、それ以外は UI に依存しないパッケージです。

| 場所 | 中身 |
|---|---|
| `app/` | アプリ本体（`package main`）。ファイル名の接頭辞で役割が分かります（下表） |
| `winassoc/` | 「このアプリで開く」と「既定のアプリ」への登録（インストーラーと本体が使う） |
| `installer/` | インストーラ・修復・更新・アンインストーラ（GUI。`installer/build.bat` で `bin/RadginSetup.exe` を作る）。`shellext/` は Windows 11 の右クリックメニュー用の DLL とパッケージ |
| `editor/` | コードエディタ部品（`editor.go` は公開する操作、描画と配置は `editor_layout.go`）：バッファ、編集、入力、補完、ホバー、検索、言語定義、巨大ファイル、アウトライン（`outline.go`）、名前の変更（`rename.go`）、マルチカーソル（`multi.go`）、ミニマップ（`minimap.go`）、折り返し（`wrap.go`）、コードの折りたたみ（`fold.go`・`fold_draw.go`）、スティッキー スクロール（`sticky.go`）、全体の差し替え（`format.go`）、import の自動追加（`autoimport.go`）、Markdown のライブ表示（`livemd.go`）、ブレークポイントの条件（`bpinfo.go`）、選択範囲の拡大縮小（`expand.go`）、問題の一覧と最後の編集位置（`problems.go`）、括弧の色分け・インデント ガイド・参照の数（`appearance.go`）、Typst の色分け（`lang_typst.go`） |
| `theme/` | 色・描画ヘルパー・アイコン・フォント読み込み |
| `core/` | コンパイル・判定・AtCoder・gdb/MI デバッガ・設定・ファイルのメモリマップ・外部チェッカーの表と実行・言語サーバー（LSP）のクライアントとサーバーの表・計算量の目安（`complexity.go`）・難易度と苦手記録（`problems.go`）・スニペット集（`snippetlib.go`）・ドキュメントの整形（`format.go`）・ブレークポイントの条件とログポイントの書式（`bpspec.go`）・コードの整理（`cleanup.go`）・Typst：取得（`typst.go`）、コンパイルと診断とプロジェクトの判定（`typst_compile.go`）、Typst 専用のフォント（`typst_fonts.go`） |
| `cxx/` | C++ の補完・ホバー・シグネチャ用の解析 |
| `sense/` | C/C++ 以外の補完・ホバー・Lint（`imports.go` は全言語の import の追加、`project.go` は別のファイルの宣言を探す）：字句解析、スコープと定義の解析、型の推定、標準ライブラリの辞書、ホバーの情報（`hover.go`）、配列のメモリ見積もり（`memory*.go`、言語ごとに分けてある）。言語ごとの解析は `brace*.go`（波括弧の言語）など。C# の DLL の中身を補完・ホバー・定義ジャンプに出す部分は `dotnet_*.go`（`meta` が DLL の読み取り、`index` が DLL ごとの索引、`section` が型を辞書の形にする処理、`msbuild`・`refs`・`proj` が .csproj と参照の解決、`native*` が DllImport の関数、`stub`・`doc` が定義の書き出しと XML の説明）、定義へ移動は `definition.go` |
| `term/` | 統合ターミナル：VT エミュレータと ConPTY（入出力が 10 秒止まったシェルはワーキングセットを空ける。待機中の PowerShell は約 80 MB → ほぼ 0） |
| `jupyter/` | Jupyter カーネル（ZeroMQ）、`.ipynb` の読み書き、Python 環境の検出、リモートの Jupyter サーバー（`remote.go`、WebSocket は `ws.go`） |
| `dap/` | Debug Adapter Protocol：debugpy / Delve / gdb（MI→DAP 変換） / jdb（Java。`jdb.go` でテキスト→DAP 変換。javac -g でコンパイルし、JDWP で起動したプログラムに jdb を接続。条件・ヒット回数・ログポイントはアダプターが再現）、`attach.go` はプロセス一覧とアタッチの開始 |
| `i18n/` | 多言語対応（[docs/translation.md](translation.md)）：`i18n.go`（言語の一覧・切り替え・`T`/`Tf`/`N`/`TC`/`Errorf`/`Err`、訳が無いときは 英語→原文）、`po.go`（gettext `.po` の読み込み。書式 `%s` が原文と違う訳は使わない）、`en.po`（英語、埋め込み）、`locale_*.go`（OS の言語）。アプリ側は `app/i18n.go`（`tr`・`trf`・言語の選択） |
| `radgix/` | 拡張機能（Radgix、[docs/radgix.md](radgix.md)）：`manifest.go`（`extension.json` の検証と権限）、`pack.go`（`.rep` の検査・チェックサム・安全な展開・作成）、`store.go`（インストール先と有効/許可の記録）、`host.go`（goja での実行・時間制限・`radgix.*` API）、`node.go`（宣言型の部品の検証）、`sdk.go`（API 表から `radgix.d.ts` とひな形を作る）。設定で無効なら、アプリ側は何も初期化しない（`app/radgix*.go`） |
| `rich/` | テキスト描画まわり |
| `third_party/` | 手を入れた外部ライブラリ（`go.mod` の `replace` で差し替え）：`typesetting`、`gio`（v0.10.3） |
| `winres/` | exe のアイコンとバージョン情報 |

`app/` の中：

| ファイル | 中身 |
|---|---|
| `main.go`, `ui.go`, `state.go`, `version.go` | 起動とメモリの解放（`RADGIN_MEMLOG=ファイル` で Go のメモリを記録）、ウィンドウ全体の描画、どこでも効くキー（`ui_keys.go`）（ツールバー、本体、ステータスバーは `ui_toolbar.go`・`ui_body.go`・`ui_statusbar.go`）、保存される状態 |
| `ui_*.go` | 共通 UI：タイトルバー、メニューバー、ダイアログ、設定（保存と既定値は `ui_settings.go`、画面は `ui_settings_screen.go`）、コマンドパレット（`ui_palette.go`）、検索バー、clangd・構文チェックの連携 |
| `cp_*.go` | 競プロモード：テスト・実行・デバッグパネル、問題取得、ストレステスト、提出、タイマー、可視化、難易度・解説・苦手記録・ACL 展開（`cp_extras.go`） |
| `gen_*.go` | 汎用モード：プロジェクトの検出と実行・ビルドのコマンド（`gen_project.go`）、Visual Studio のソリューションと MSBuild（`gen_solution.go`）、プロジェクトのない C# の実行（`gen_dotnet_run.go`）、新規プロジェクトの雛形（`gen_newproject.go`）、タブとファイル、タブの列とドラッグ（`gen_tabstrip.go`）、バイナリエディタ（`gen_hex.go`）、PDF ビューア（`gen_pdf.go`、描画は Windows 標準の `Windows.Data.Pdf` を呼ぶ `sys_pdf_windows.go`）、jsonl・csv・safetensors・PyTorch・ONNX のビューア（`gen_dataview.go`、統計とグラフは `gen_datastats.go`、モデルは `ml_models.go`、構造の図は `ml_graph.go` と `ml_graphview.go`、学習ログのグラフは `ml_logchart.go`）、全体検索（`gen_search.go`、正規表現と置換は `gen_search_replace.go`）、アウトラインとパンくず（`gen_outline.go`）、Git（`gen_git.go`、ツリーは `gen_gitgraph.go`、ステージとコミットは `gen_gitcommit.go`）、差分ビューア（`gen_diffview.go`）、エディターの分割（`gen_split.go`）、タブのメニューと分割を閉じる × （`gen_tabmenu.go`）、Notebook の変数（`gen_notebook_vars.go`）、エクスプローラー（右クリックメニューとキーは `gen_tree.go`、新規・名前の変更・削除・コピーと複数選択は `gen_tree_ops.go`、ドラッグ中の入る先の表示は `gen_dropmark.go`）、ターミナル（`gen_terminal.go`、下のパネルは `gen_panel.go`、ターミナル本体は `gen_termview.go`）、Jupyter Notebook（`gen_notebook.go`、カーネルは `gen_kernel.go`、キー操作は `gen_notebook_keys.go`）、実行とデバッグ、外部チェッカーと言語サーバーの連携、Markdown の表示（`gen_notebook_md.go`、.md の横プレビューは `gen_mdpreview.go`）、折りたたみ・参照の検索・整形の操作（`gen_fold.go`・`gen_refs.go`・`gen_format.go`）、tasks.json と launch.json（`gen_tasks.go`・`gen_launch.go`、変数は `gen_vars.go`）、複数フォルダーのワークスペース（`gen_workspace.go`）、ブレークポイントの条件・関数ブレークポイント・例外で停止（`gen_bpinfo.go`）、プロセスにアタッチ（`gen_attach.go`）、問題パネル・進む・最後の編集位置（`gen_problems.go`）、フォルダー内のシンボルとタスク一覧（`gen_wssym.go`）、ズーム・Zen・中央寄せ（`gen_view.go`）、ローカル履歴・一括置換の取り消し（`gen_history.go`）、コードの整理・C# の型ブラウザー（`gen_cleanup.go`）、Typst：PDF のライブ プレビュー（`gen_typst.go`。PDF ビューアの差し替えは `gen_pdf.go` の `reload`）、入手と書き出しのコマンド（`gen_typst_cmd.go`）、専用フォントの追加と一覧（`gen_typst_fonts.go`）、選択ダイアログまたは手入力（`ui_pick.go`） |
| `sys_*.go` | OS 依存の処理（`_windows` / `_other`）：ドラッグ＆ドロップ（受け取りは OLE の `sys_droptarget_windows.go`、だめなら `WM_DROPFILES` の `sys_drop_windows.go`、外へ出すのは `sys_filedrag_windows.go`）、ゴミ箱、二重起動防止（`sys_instance_windows.go`）、終了（`sys_exit_windows.go`。`os.Exit` は DLL の後片付けで固まることがあるので使わない）、Discord、GPU の表示と履歴グラフ（`sys_gpu.go`）、PDF の描画（`sys_pdf_windows.go`）、SSH（`sys_ssh.go`）など |
| `assets/` | 埋め込むファイル（Seti アイコンフォント） |

### `third_party/gio` の変更点

Gio v0.10.3 からの変更は 3 ファイルだけです。Gio を新しい版に上げるときは、これを移してください。

- `internal/d3d11/d3d11_windows.go` — スワップチェーンをフリップ方式（`FLIP_DISCARD`、だめなら `FLIP_SEQUENTIAL`、どちらもだめなら元の方式）で作る。ウィンドウ大の画像のコピーがプロセス内に残らず、1920×1080 で数 MB〜10MB ほど省メモリ。`CreateRenderTargetViewSRGB` を追加
- `app/d3d11_windows.go` — フリップ方式のときは sRGB のビューで描く（色は元と同じ）
- `gesture/gesture.go` — `Scroll.Mods()` を追加（ホイールのときの修飾キー。Ctrl+ホイールのズームに使う）

## ファイルアイコン

フォルダ一覧のファイルアイコンは、VS Code 標準の Seti アイコン（MIT ライセンス、(c) 2014 Jesse Weed）を使っています。ライセンス全文は `app/assets/seti-LICENSE.txt` にあります。

## 描画の差分更新（GPU 使用率の軽減）

`third_party/gio/gpu/damage.go`：前のフレームと描画命令を比べ、変わった範囲だけを描き直す。ウィンドウ全体は
フレーム間で残る別テクスチャに描き、変わった範囲だけを画面へ写す（スワップチェーンは FLIP_SEQUENTIAL・2 枚で、
直近 2 フレームの変更範囲を写す。ただし実機で古い絵が残ったため、既定では毎回全体を写す。`RADGIN_PARTIALCOPY=1` で部分コピー）。タブのドラッグ中の GPU 使用率が約 8% → 約 3%（約 56fps）。
既定では無効（実機で不安定だったため）。`RADGIN_DAMAGE=1` で有効にする。`RADGIN_MEMLOG` のログに `dmgFull`/`dmgPart` が出る。
確認テスト：`RADGIN_GPU_TEST=1 go test ./app -run TestPartialRedraw`

## 隠し機能（osu!モード）

コマンドパレットで `welcome_to_osu!` と打って Enter を押すと、osu!モードがオンになり、設定の「エディター」に「osu!モード」と「osu!モードの音」が出ます（`core.Settings` の `OsuUnlocked`・`OsuMode`・`OsuSound`）。オンの間、打った文字は現れるときにふわっと出て、消した文字は行から落ちて消え（`editor/osu.go`）、マウスの通り道に osu! のような細い白い線の軌跡が残り、文字を打ったときと Backspace・Delete で消したときに、それぞれ指定した WAV を鳴らします（`app/osu.go`、`app/sys_sound_windows.go`）。osu! の効果音や画像は同梱しません。オフの間は何も動きません。
