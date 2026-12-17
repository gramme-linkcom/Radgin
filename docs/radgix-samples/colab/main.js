// Colab — Google Colab のランタイムを、ノートブックのカーネルにする拡張機能。
//
// 流れ（Google 公式の VS Code 拡張 googlecolab/colab-vscode と同じ API）:
//  1. Google にサインインする（自分で作った OAuth クライアントで）
//  2. Colab の API でランタイムを割り当ててもらう
//       POST https://colaboratory.googleapis.com/v1beta/runtimes
//  3. 返ってきた connectionInfo の url に、token をヘッダーに付けて Jupyter でつなぐ
//
// OAuth クライアントの作り方: docs/radgix-colab.md

const API = "https://colaboratory.googleapis.com";
const TOKEN_URL = "https://oauth2.googleapis.com/token";
const SCOPES = ["profile", "email", "https://www.googleapis.com/auth/colaboratory"];

let state = "";     // パネルの下に出す、いまの様子

function cfg() {
  return { id: radgix.secrets.get("clientId") || "", secret: radgix.secrets.get("clientSecret") || "" };
}

function token() {
  const t = radgix.secrets.get("token");
  return t ? JSON.parse(t) : null;
}

function saveToken(t, old) {
  const v = {
    access: t.access_token,
    refresh: t.refresh_token || (old && old.refresh) || "",
    expiry: Date.now() + ((t.expires_in || 3600) - 60) * 1000,
  };
  radgix.secrets.set("token", JSON.stringify(v));
  return v;
}

function say(s) {
  state = s;
  radgix.ui.status(s ? "Colab: " + s : "");
  radgix.ui.refresh();
}

// ---- サインイン

function signIn(next) {
  const c = cfg();
  if (!c.id) {
    say("先に、パネルで OAuth クライアントの ID を入れてください");
    return;
  }
  say("ブラウザーでサインインしてください…");
  radgix.auth.oauth({
    authUrl: "https://accounts.google.com/o/oauth2/v2/auth",
    tokenUrl: TOKEN_URL,
    clientId: c.id,
    clientSecret: c.secret,
    scopes: SCOPES,
    params: { access_type: "offline", prompt: "consent" },
  }, function (err, t) {
    if (err) { say("サインインできません: " + err); return; }
    saveToken(t, null);
    say("サインインしました");
    if (next) next();
  });
}

// withToken(cb): 有効なアクセストークンで cb(null, access) を呼ぶ（切れていたら更新）
function withToken(cb) {
  const t = token();
  if (!t) { cb("サインインしていません（コマンド「Colab: サインイン」）"); return; }
  if (Date.now() < t.expiry) { cb(null, t.access); return; }
  if (!t.refresh) { cb("サインインし直してください"); return; }
  const c = cfg();
  const form = "grant_type=refresh_token&refresh_token=" + encodeURIComponent(t.refresh) +
    "&client_id=" + encodeURIComponent(c.id) + (c.secret ? "&client_secret=" + encodeURIComponent(c.secret) : "");
  radgix.net.fetch({ url: TOKEN_URL, method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: form },
    function (err, res) {
      if (err) { cb(err); return; }
      if (res.status !== 200) {
        // テスト中の OAuth クライアントは、7 日でサインインが切れる
        radgix.secrets.delete("token");
        cb("サインインが切れました。もう一度サインインしてください（" + res.status + "）");
        return;
      }
      cb(null, saveToken(JSON.parse(res.body), t).access);
    });
}

// api(method, path, body, cb): Colab の API を呼ぶ。cb(err, JSON)
function api(method, path, body, cb) {
  withToken(function (err, access) {
    if (err) { cb(err); return; }
    radgix.net.fetch({
      url: API + path, method: method, timeoutMs: 90000,
      headers: { "Authorization": "Bearer " + access, "Content-Type": "application/json", "Accept": "application/json" },
      body: body ? JSON.stringify(body) : "",
    }, function (err, res) {
      if (err) { cb(err); return; }
      let j = {};
      try { j = res.body ? JSON.parse(res.body) : {}; } catch (e) { }
      if (res.status >= 300) {
        cb("Colab の API がエラーを返しました（" + res.status + "）: " + ((j.error && j.error.message) || res.body.slice(0, 200)));
        return;
      }
      cb(null, j);
    });
  });
}

// ---- ランタイム

function uuid() {
  let s = "";
  for (let i = 0; i < 32; i++) s += Math.floor(Math.random() * 16).toString(16);
  return s.slice(0, 8) + "-" + s.slice(8, 12) + "-4" + s.slice(13, 16) + "-a" + s.slice(17, 20) + "-" + s.slice(20);
}

function opError(op) {
  const e = op.error;
  if (!e) return "";
  const reason = ((e.details || []).find(function (d) { return d.reason; }) || {}).reason || "";
  if (reason === "TOO_MANY_ACTIVE_RUNTIMES") return "使っているランタイムが多すぎます（「Colab: ランタイムを解放」）";
  if (reason === "QUOTA_EXCEEDED_USAGE_TIME") return "Colab の使用量の上限に達しました";
  if (reason === "DENYLISTED") return "このアカウントは Colab のサーバーを使えません";
  return e.message || ("エラー " + e.code);
}

// waitOp: 割り当ての操作が終わるまで待つ（1 回 60 秒、10 回まで）
function waitOp(op, n, cb) {
  if (op.done) {
    const e = opError(op);
    if (e) { cb(e); return; }
    cb(null, op.response);
    return;
  }
  if (n >= 10) { cb("ランタイムの割り当てが終わりません"); return; }
  const id = (op.name || "").replace(/^operations\//, "");
  api("GET", "/v1/operations/" + encodeURIComponent(id) + ":wait?timeout=60s", null, function (err, next) {
    if (err) { cb(err); return; }
    waitOp(next, n + 1, cb);
  });
}

// assign(spec, cb): 同じ種類のランタイムがあれば使い回し、なければ割り当ててもらう
function assign(spec, cb) {
  api("GET", "/v1beta/runtimes", null, function (err, list) {
    if (err) { cb(err); return; }
    const same = (list.runtimes || []).find(function (r) {
      const s = r.runtimeSpec || {};
      return s.variant === spec.variant && (s.accelerator || "NONE") === spec.accelerator;
    });
    if (same) {
      // つなぎ直すたびに、新しい connectionInfo をもらう（token には期限がある）
      api("GET", "/v1beta/" + same.name, null, cb);
      return;
    }
    say("ランタイムを割り当てています…（1 分ほどかかることがあります）");
    api("POST", "/v1beta/runtimes?requestId=" + uuid(), { runtimeSpec: spec }, function (err, op) {
      if (err) { cb(err); return; }
      waitOp(op, 0, cb);
    });
  });
}

function provide(id, label, detail, spec) {
  radgix.kernel.provide({
    id: id, label: label, detail: detail,
    connect: function (done) {
      const go = function () {
        assign(spec, function (err, rt) {
          if (err) { say(""); done(err); return; }
          const c = rt && rt.connectionInfo;
          if (!c || !c.url || !c.token) { say(""); done("Colab から接続先が返りません"); return; }
          say("つなぎました: " + label);
          done(null, { url: c.url, headers: { "X-Colab-Runtime-Proxy-Token": c.token } });
        });
      };
      if (!token()) { signIn(go); return; }
      go();
    },
  });
}

provide("cpu", "Colab (CPU)", "Google Colab のランタイム", { variant: "VARIANT_CPU", accelerator: "NONE", shape: "SHAPE_STANDARD" });
provide("t4", "Colab (GPU T4)", "Google Colab の GPU ランタイム", { variant: "VARIANT_GPU", accelerator: "T4", shape: "SHAPE_STANDARD" });

function release() {
  api("GET", "/v1beta/runtimes", null, function (err, list) {
    if (err) { say(err); return; }
    const rs = list.runtimes || [];
    if (!rs.length) { say("使っているランタイムはありません"); return; }
    let left = rs.length;
    rs.forEach(function (r) {
      api("DELETE", "/v1beta/" + r.name, null, function (err) {
        if (err) say(err);
        if (--left === 0 && !err) say(rs.length + " 個のランタイムを解放しました");
      });
    });
  });
}

radgix.command("signin", "サインイン", function () { signIn(null); });
radgix.command("signout", "サインアウト", function () { radgix.secrets.delete("token"); say("サインアウトしました"); });
radgix.command("release", "ランタイムを解放", release);

// ---- パネル

radgix.ui.panel({
  title: "Colab",
  tab: true,
  icon: "cloud",
  render: function () {
    const c = cfg();
    const kids = [{ type: "heading", text: "Google Colab" }];
    if (!c.id) {
      kids.push(
        { type: "text", text: "Google Cloud で作った OAuth クライアント（デスクトップ アプリ）の値を入れてください。作り方は docs/radgix-colab.md にあります。" },
        { type: "input", id: "clientId", placeholder: "クライアント ID（Enter で保存）" },
        { type: "input", id: "clientSecret", placeholder: "クライアント シークレット（Enter で保存）" });
    } else {
      kids.push(
        { type: "text", dim: true, text: token() ? "サインインしています" : "サインインしていません" },
        { type: "row", children: [
          { type: "button", id: token() ? "signout" : "signin", text: token() ? "サインアウト" : "サインイン" },
          { type: "button", id: "release", text: "ランタイムを解放" },
        ] },
        { type: "text", dim: true, text: "ノートブックのカーネルで「Colab (CPU)」か「Colab (GPU T4)」を選ぶと、つながります。" },
        { type: "separator" },
        { type: "button", id: "reset", text: "OAuth クライアントを入れ直す" });
    }
    if (state) kids.push({ type: "separator" }, { type: "text", text: state });
    return { type: "column", children: kids };
  },
  onEvent: function (id, value) {
    if (id === "clientId" && value.trim()) radgix.secrets.set("clientId", value.trim());
    if (id === "clientSecret" && value.trim()) radgix.secrets.set("clientSecret", value.trim());
    if (id === "signin") signIn(null);
    if (id === "signout") { radgix.secrets.delete("token"); say("サインアウトしました"); }
    if (id === "release") release();
    if (id === "reset") {
      ["clientId", "clientSecret", "token"].forEach(function (k) { radgix.secrets.delete(k); });
      say("");
    }
  },
});
