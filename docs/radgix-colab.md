# Colab 拡張機能（Radgix のサンプル）

Google Colab のランタイム（CPU・GPU・TPU）を、Radgin のノートブック（`.ipynb`）のカーネルとして使う拡張機能です。中身は [`radgix-samples/colab/`](radgix-samples/colab/) にあります。

仕組みは Google 公式の VS Code 拡張（[googlecolab/colab-vscode](https://github.com/googlecolab/colab-vscode)、Apache-2.0）が使ってきた API と同じです。

1. ブラウザーで Google にサインインする（あなたが作った OAuth クライアントで）
2. 使える GPU・TPU とコンピューティング ユニットを聞く（`colab.pa.googleapis.com/v1/user-info`）。この API は Google の非公開 API で、自分で作ったクライアントでは「Colab Private API has not been used in project … or it is disabled」と断られることがあります。そのときは T4・L4・A100・H100・TPU を候補に出し、使えない種類は割り当てのときに Colab が断ります（パネルにはアカウントの情報が出ません）
3. ランタイムを割り当ててもらう（`colab.research.google.com/tun/m/assign`）
4. 返ってきた接続先に、鍵をヘッダーに付けて Jupyter でつなぐ
5. つないでいる間、RAM・GPU・ディスクの使用率を 15 秒ごとに読み、5 分ごとに「使っています」と知らせる

v0.2.0 までは公開 API（`colaboratory.googleapis.com`）を使っていましたが、この API は Google に許可された Cloud プロジェクトでしか使えず、自分で作ったクライアントでは動きませんでした。

Radgin 本体は、Google のクライアント ID を持っていません。**OAuth クライアントは、使う人がそれぞれ自分で作ります**（無料です）。

## 1. OAuth クライアントを作る（最初に一度だけ）

1. [Google Cloud Console](https://console.cloud.google.com/) を開き、新しいプロジェクトを作ります（名前は何でもかまいません）。クレジットカードの登録は要りません。
2. 「Google Auth Platform」（以前の「OAuth 同意画面」）を開いて、設定します。
   - アプリ名とサポート用のメールアドレス（自分のもの）を入れます。
   - 対象（ユーザーの種類）は **外部**、公開ステータスは **テスト** のままにします。
   - **テストユーザー** に、Colab で使う自分の Google アカウントを追加します。
   - 「データアクセス」（スコープ）に、`https://www.googleapis.com/auth/colaboratory` を追加します（一覧にないときは「スコープを手動で追加」に貼ります）。`profile` と `email` も追加します。
3. 「クライアント」→「クライアントを作成」で、種類を **デスクトップ アプリ** にして作ります。
4. 表示される **クライアント ID** と **クライアント シークレット** を控えます。

デスクトップ アプリのシークレットは、Google の扱いでも秘密になりません（PC の中に置かれる前提）。それでも、他の人には渡さないでください。

## 2. Radgin に入れる

1. 設定で「Radgix を有効にする」をオンにして、Radgin を起動し直します。
2. `docs/radgix-samples/colab` フォルダーを開き、コマンドパレットの「Radgix: 拡張を .rep に書き出す」で `.rep` を作って、Radgin にドロップします。
3. インストールの画面で、求める権限（`ui`・`net`・`auth`・`secrets`・`kernel`）と、つなぐ相手（`colab.research.google.com`・`colab.pa.googleapis.com`・`oauth2.googleapis.com`・`*.colab.dev`・`*.colab.googleusercontent.com`）を確かめて、入れます。
4. 左端のアクティビティバーに、雲のアイコン（Colab）のタブが増えます。そのパネルに、控えたクライアント ID とシークレットを入れて、それぞれ Enter を押します。

## 3. 使う

1. ノートブックを開いて、カーネルの選択で **Colab (CPU)**・**Colab (GPU T4)** などを選びます。**Colab (GPU L4)**・**Colab (GPU A100)**・**Colab (GPU H100)**・TPU も候補にあります（無料版で使える GPU は、ふつう T4 だけです）。パネルにも「選べる種類」と、プランでは使えない種類が出ます。
2. 初回はブラウザーが開くので、テストユーザーに入れたアカウントでサインインして、許可します。
3. ランタイムが割り当てられると（1 分ほどかかることがあります）、セルが Colab で動きます。
4. つないでいる間、パネルに RAM・GPU の使用率と GPU メモリ・ディスクが、ステータスバーに GPU の使用率と RAM が出ます（15 秒ごと）。パネルには、プラン・コンピューティング ユニットの残り・いまの消費・無料枠の残りの目安も出ます。
5. 使い終わったら、パネルかコマンドパレットの「Colab: ランタイムを解放」で返します。返さないと、Colab の使用量を使い続けます。

## 保存されるもの

- クライアント ID・シークレットと、サインインの鍵は、この Windows ユーザーだけが読める形（DPAPI）で暗号化して、`%APPDATA%\radgin\extensions\.secrets\colab.json` に保存します。
- パネルの「OAuth クライアントを入れ直す」か「サインアウト」で消せます。

## 注意

- 公開ステータスが **テスト** のクライアントでは、サインインが **7 日で切れます**。切れたら、もう一度サインインしてください。
- 使えるのは、テストユーザーに入れたアカウントだけです（100 人まで）。
- Colab の利用規約と使用量の上限は、ブラウザーで使うときと同じです。無料版では GPU が使えないこともあります。
- Colab のサーバーは、送り手を表すヘッダー `X-Colab-Client-Agent` がないと、Jupyter への接続を受け付けません。そのため、この拡張は公式の VS Code 拡張と同じ値（`vscode`）を送ります。Google の非公開の API なので、Google の都合で予告なく使えなくなることがあります。
- うまくいかないときは、パネルの下に Colab が返したエラーの全文が出ます。
- この拡張は、まだ本物の Colab ではテストしていません（偽の Colab のサーバーを使ったテストだけです）。
