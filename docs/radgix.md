# Radgix（拡張機能）

Radgix は Radgin の実験的な拡張の仕組みです。JavaScript（[goja](https://github.com/dop251/goja)）で書いた拡張機能を、Radgin の中で動かします。
**初期設定では無効**で、無効のあいだは拡張の仕組みは何も読み込まれません。

> 拡張機能は第三者が作ったプログラムです。その内容・動作・安全性・損害について、Radgin の開発者は責任を負いません。信頼できる配布元のものだけを入れてください。

## 使い方

1. 設定 →「Radgix（拡張機能）を有効にする」にチェックを入れて保存し、Radgin を再起動します。
2. 拡張パック（`.rep`）をウィンドウにドロップするか、コマンドパレットの「Radgix: 拡張パックをインストール…」を選びます。
3. 出てくる画面で、**ファイル名と SHA-256**、拡張機能の名前・発行元、**求める権限**、免責を確認します。配布元が公開しているチェックサムを貼り付けると比較され、**一致しないと入れられません**。確認のチェックを入れると「インストール」が押せます。
4. 左端の「拡張機能」（Radgix を有効にしたときだけ出ます）に一覧が出ます。選ぶと、エディター側の「拡張機能」タブに詳細（有効/無効・削除・権限・ログ・エラー）が開きます。権限はあとからチェックを外して取り上げられます。

Radgix が無効のときに `.rep` を渡すと、「この機能は無効化されています。」と出ます。

拡張が暴走したり壊れたりしたときは、`radgin.exe --radgix-safe` で起動すると、拡張機能を 1 つも読み込みません。

## 安全のしくみ

- 拡張が使える API は、`extension.json` の `permissions` に書き、**インストール時にあなたが許可したもの**だけです。許可のない操作は失敗し、拡張のログに理由が残ります。
- ネットワーク（`net`）は、`extension.json` の `hosts` に書かれた相手に https でだけつなげます（http はこの PC の 127.0.0.1 だけ）。リダイレクト先も同じ制限です。インストールの画面に、つなぐ相手が出ます。
- ブラウザーでのサインイン（`auth`）は、OAuth 2.0（PKCE）で、答えを 127.0.0.1 で受け取ります。鍵を受け取る `tokenUrl` も `hosts` の中だけです。
- 保存した秘密（`secrets`）は、この Windows ユーザーだけが読める形（DPAPI）で暗号化します。
- ノートブックのカーネル（`kernel`）を出す拡張には、セルの中身が渡ります（拡張が決めたサーバーで動くため）。
- プロセスの起動（`process`）は、この版にはありません。
- ファイルは、開いているフォルダーの中の読み取り（`fs.read`）だけです。外へは出られません。
- スクリプトは、1 回の呼び出しごとに 0.5 秒（読み込みは 2 秒）で止められます。3 回止められた拡張は停止します。
- `.rep` は、展開前に検査します（`..` や絶対パス、リンクは拒否。20 MB / 展開後 60 MB / 500 ファイルまで）。
- 自動更新はありません。入れ替えは、新しい `.rep` を同じ手順で入れたときだけです。

## 拡張機能の作り方

コマンドパレットの「Radgix: 新しい拡張を作る」で、ひな形（`extension.json`、`main.js`、`radgix.d.ts`、`jsconfig.json`）ができます。`radgix.d.ts` を VS Code などの TypeScript 対応エディタで読み込むと、補完と型の確認ができます（`checkJs` で JavaScript にも効きます）。ビルドは要りません。

配るときは、「Radgix: 拡張を .rep に書き出す」で `.rep`（中身は zip）にします。サンプルは [`docs/radgix-samples/`](radgix-samples/)（`word-count`、`todo-list`、Google Colab につなぐ `colab`：使い方は [radgix-colab.md](radgix-colab.md)）です。

### extension.json

```json
{
  "id": "word-count",
  "name": "Word Count",
  "version": "1.0.0",
  "publisher": "あなたの名前",
  "description": "説明",
  "api": 1,
  "main": "main.js",
  "permissions": ["ui", "editor.read"]
}
```

`id` は英小文字・数字・`.` `_` `-` の 2〜64 文字（フォルダー名にもなります）。`net` か `auth` を使う拡張は、つなぐ相手を `"hosts": ["api.example.com", "*.example.org"]` のように書きます（20 個まで）。`api` は、必要な Radgix API の版です。この Radgin より新しい版を求める拡張は入れられません。

### 権限

| 権限 | できること |
|---|---|
| `ui` | サイドバーのパネル、ステータスバーの項目、通知 |
| `editor.read` | 開いているファイルの内容・選択範囲・パスを読む |
| `editor.write` | 選択範囲や内容を置き換える（元に戻す 1 回分） |
| `fs.read` | 開いているフォルダーの中のファイルを読む（2 MB まで） |
| `net` | `hosts` の相手に HTTP で送る（API 2） |
| `auth` | ブラウザーでサインインして、鍵を受け取る（API 2） |
| `secrets` | 値を暗号化して保存する（API 2） |
| `kernel` | ノートブックのカーネルを足す（API 2） |

### API（`radgix.*`、API 版 2）

型は、ひな形に入る `radgix.d.ts` にあります（Radgin の API 表から作られ、テストで実物と照らし合わせています）。

| API | 権限 | 内容 |
|---|---|---|
| `radgix.api` | | API の版（数値） |
| `radgix.log(...)` / `console.log` | | 拡張のログに書く |
| `radgix.after(ms, callback)` | | ms ミリ秒後に callback を 1 回呼ぶ（1 秒〜1 時間。待っているのは 20 個まで。繰り返すときは callback の中でもう一度呼ぶ） |
| `radgix.command(id, title, run)` | | コマンドパレットに「拡張名: title」を出す（50 個まで） |
| `radgix.on(event, handler)` | | `start`（読み込み後）、`open`、`save`。`handler({path})` |
| `radgix.ui.status(text, tooltip?)` | `ui` | ステータスバーの文字（60 文字まで） |
| `radgix.ui.notify(text)` | `ui` | 下の行にメッセージ |
| `radgix.ui.panel({title, render, onEvent, tab, icon})` | `ui` | サイドバー「拡張機能」にパネル。`tab: true` なら、左端のアクティビティバーに専用のタブを持ち、パネルはそこに出る（`icon` は `cloud`・`play`・`bug`・`search`・`files`・`git`・`outline`・`gear`・`terminal` のどれか。ないときは `title` の最初の 1 文字） |
| `radgix.ui.refresh()` | `ui` | パネルを描き直す |
| `radgix.editor.path()` | `editor.read` | 開いているファイルのパス |
| `radgix.editor.getText()` / `getSelection()` | `editor.read` | 内容 / 選択範囲 |
| `radgix.editor.replaceSelection(s)` / `setText(s)` | `editor.write` | 置き換え |
| `radgix.fs.read(rel)` | `fs.read` | 開いているフォルダーからの相対パスで読む |
| `radgix.net.fetch({url, method, headers, body, timeoutMs}, cb)` | `net` | 送って、`cb(err, {status, headers, body})`（応答 4 MB まで、同時に 8 件まで） |
| `radgix.auth.oauth({authUrl, tokenUrl, clientId, clientSecret, scopes, params}, cb)` | `auth` | ブラウザーでサインインして、`cb(err, 鍵の JSON)`（5 分で打ち切り） |
| `radgix.secrets.get(key)` / `set(key, value)` / `delete(key)` | `secrets` | 暗号化した値の保存（64 KB まで） |
| `radgix.kernel.provide({id, label, detail, connect})` | `kernel` | カーネルの候補に足す。選ばれると `connect(done)`、`done(null, {url, headers})` で Jupyter サーバーを返す |

`net`・`auth`・`kernel` の `cb` と `done` は、あとで（応答が来たとき）呼ばれます。待っている間も Radgin は止まりません。

### パネル（宣言型の部品）

`render` は、画面の**データ**を返します（描くのは Radgin）。`render` が呼ばれるのは、最初と、イベントのあと、`ui.refresh()` のときだけです。

| `type` | 使う項目 | 内容 |
|---|---|---|
| `heading` / `text` | `text`（`dim`） | 見出し / 文字 |
| `button` | `id`, `text` | ボタン。押すと `onEvent(id, "")` |
| `input` | `id`, `value`, `placeholder` | 入力欄。Enter で `onEvent(id, 入力した文字)` |
| `list` | `id`, `items` | 行の一覧。選ぶと `onEvent(id, "行の番号")` |
| `table` | `header`, `rows` | 表（見るだけ） |
| `row` / `column` | `children` | 横 / 縦に並べる |
| `separator` | | 区切り線 |

上限: 部品 400 個、深さ 6、文字 2000 バイト、一覧と表は 500 行。キャンバスや Web 表示はありません。

## この版でできないこと

- 下のパネル、ダイアログ、パレットの選択肢を拡張から出すこと（サイドバーのパネル、ステータスバー、通知、コマンドだけです）
- プロセスの起動
- 拡張の自動更新、配布サイト
- `.rep` ファイルの関連付け（ドロップとコマンドから入れます）

## 実装の場所

`radgix/`（`manifest.go` 検証、`pack.go` 検査・展開・作成、`store.go` 保存、`host.go` 実行、`node.go` 部品、`sdk.go` API 表と `radgix.d.ts`、`net.go` 通信・サインイン・秘密・カーネル）と、アプリ側の `app/radgix*.go`。
