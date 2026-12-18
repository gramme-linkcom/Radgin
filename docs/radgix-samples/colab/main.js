// Colab — Google Colab のランタイムを、ノートブックのカーネルにする拡張機能。
//
// 流れ（Google 公式の VS Code 拡張 googlecolab/colab-vscode が使っている API）:
//  1. Google にサインインする（自分で作った OAuth クライアントで）
//  2. 使える GPU などを聞く      GET  https://colab.pa.googleapis.com/v1/user-info
//     （この API は、自分で作ったクライアントでは断られることがある。そのときは
//      よく知られた種類を候補に出し、割り当てで断られたらそのエラーを見せる）
//  3. ランタイムを割り当ててもらう GET/POST https://colab.research.google.com/tun/m/assign
//  4. 返ってきた runtimeProxyInfo の url に、token をヘッダーに付けて Jupyter でつなぐ
//  5. つないでいる間は、使用率を 15 秒ごとに見て、5 分ごとに「使っています」と知らせる
//
// colaboratory.googleapis.com（公開 API）は、Google に許可された Cloud プロジェクトでないと
// 使えないので、使っていません。
// Colab のサーバーは、送り手を表すヘッダー X-Colab-Client-Agent がないと Jupyter への
// 接続を受け付けないため、公式拡張と同じ値を送ります。
//
// OAuth クライアントの作り方: docs/radgix-colab.md

const COLAB = "https://colab.research.google.com";
const GAPI = "https://colab.pa.googleapis.com";
const TOKEN_URL = "https://oauth2.googleapis.com/token";
const SCOPES = ["profile", "email", "https://www.googleapis.com/auth/colaboratory"];
const AGENT = { "X-Colab-Client-Agent": "vscode" };

let state = "";     // パネルの下に出す、いまの様子
let lastErr = "";   // 最後のエラー（パネルに全文を出す）
let info = null;    // user-info（使える GPU、コンピューティング ユニット）
let infoErr = "";  // user-info を読めなかったわけ（読めなくても、割り当てと使用率は使える）
let cur = null;     // つないでいるランタイム {label, endpoint, url, token}
let usage = null;   // cur の使用率（/api/colab/resources）
let polling = false;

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
  radgix.ui.refresh();
}

function fail(s) {
  lastErr = s;
  say("");
  radgix.ui.status("Colab: エラー（パネルを見てください）");
}

function gb(b) { return (b / 1073741824).toFixed(1); }

// ---- サインイン

function signIn(next) {
  const c = cfg();
  if (!c.id) {
    fail("先に、パネルで OAuth クライアントの ID を入れてください");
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
    if (err) { fail("サインインできません: " + err); return; }
    saveToken(t, null);
    lastErr = "";
    say("サインインしました");
    loadInfo();
    if (next) next();
  });
}

// withToken(cb): 有効なアクセストークンで cb(null, access) を呼ぶ（切れていたら更新）
function withToken(cb) {
  const t = token();
  if (!t) { cb("サインインしていません（パネルの「サインイン」）"); return; }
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

function merge(a, b) {
  const o = {};
  Object.keys(a || {}).forEach(function (k) { o[k] = a[k]; });
  Object.keys(b || {}).forEach(function (k) { o[k] = b[k]; });
  return o;
}

// req(method, url, headers, cb): サインインした状態で送る。cb(err, JSON, status)
function req(method, url, headers, cb) {
  withToken(function (err, access) {
    if (err) { cb(err); return; }
    if (url.indexOf(COLAB) === 0) url += (url.indexOf("?") < 0 ? "?" : "&") + "authuser=0";
    radgix.net.fetch({
      url: url, method: method, timeoutMs: 90000,
      headers: merge(merge(AGENT, { "Authorization": "Bearer " + access, "Accept": "application/json" }), headers),
    }, function (err, res) {
      if (err) { cb(err); return; }
      let body = res.body || "";
      if (body.indexOf(")]}'") === 0) body = body.slice(body.indexOf("\n") + 1); // XSSI よけ
      let j = {};
      try { j = body ? JSON.parse(body) : {}; } catch (e) { }
      if (res.status >= 300) {
        const m = (j.error && j.error.message) || body.slice(0, 300);
        cb("Colab がエラーを返しました（" + res.status + " " + method + " " + url.replace(/\?.*/, "") + "）: " + m, j, res.status);
        return;
      }
      cb(null, j, res.status);
    });
  });
}

// ---- 使える種類

const NAMES = { DEFAULT: "CPU", GPU: "GPU", TPU: "TPU" };

function variantOf(v) {
  if (v === "VARIANT_GPU" || v === "GPU") return "GPU";
  if (v === "VARIANT_TPU" || v === "TPU") return "TPU";
  return "DEFAULT";
}

function label(variant, accel) {
  return variant === "DEFAULT" ? "Colab (CPU)" : "Colab (" + NAMES[variant] + " " + accel + ")";
}

function provide(variant, accel) {
  const id = (variant + "-" + (accel || "none")).toLowerCase();
  radgix.kernel.provide({
    id: id, label: label(variant, accel), detail: "Google Colab のランタイム",
    connect: function (done) {
      const go = function () {
        assign(variant, accel, function (err, a) {
          if (err) { fail(err); done(err); return; }
          cur = { label: label(variant, accel), endpoint: a.endpoint, url: a.url, token: a.token };
          remember(a.endpoint);
          lastErr = "";
          say("つなぎました: " + cur.label);
          startPolling();
          done(null, { url: a.url, headers: merge(AGENT, { "X-Colab-Runtime-Proxy-Token": a.token }) });
        });
      };
      if (!token()) { signIn(go); return; }
      go();
    },
  });
}

// loadInfo: 使える GPU・TPU と、コンピューティング ユニットを聞いて、カーネルの候補に足す
function loadInfo() {
  req("GET", GAPI + "/v1/user-info?get_ccu_consumption_info=true", null, function (err, j, status) {
    if (err) {
      info = null;
      infoErr = status === 403
        ? "アカウントの情報（使える種類・コンピューティング ユニット）は、このクライアントでは読めません（Google の非公開 API のため）。GPU の割り当てと使用率は使えます。"
        : err;
      radgix.ui.refresh();
      return;
    }
    info = j;
    infoErr = "";
    (j.eligibleAccelerators || []).forEach(function (a) {
      const v = variantOf(a.variant);
      (a.models || []).forEach(function (m) { provide(v, String(m).toUpperCase()); });
    });
    radgix.ui.refresh();
  });
}

// ---- ランタイム

function known() { return JSON.parse(radgix.secrets.get("endpoints") || "[]"); }

function remember(ep) {
  const k = known().filter(function (e) { return e !== ep; });
  k.push(ep);
  radgix.secrets.set("endpoints", JSON.stringify(k.slice(-10)));
}

function nbh() {
  // ノートブックの印（Colab はこれごとにランタイムを割り当てる）。拡張機能ごとに 1 つ
  let h = radgix.secrets.get("nbh");
  if (!h) {
    const c = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
    h = "";
    for (let i = 0; i < 22; i++) h += c[Math.floor(Math.random() * 64)];
    radgix.secrets.set("nbh", h);
  }
  return h;
}

function assignURL(variant, accel) {
  let u = COLAB + "/tun/m/assign?nbh=" + nbh();
  if (variant !== "DEFAULT") u += "&variant=" + variant;
  if (accel) u += "&accelerator=" + encodeURIComponent(accel);
  return u;
}

function outcomeError(o) {
  if (o === 1 || o === 2 || o === "QUOTA_DENIED_REQUESTED_VARIANTS" || o === "QUOTA_EXCEEDED_USAGE_TIME")
    return "Colab の使用量の上限に達したか、この種類を使う枠がありません";
  if (o === 5 || o === "DENYLISTED") return "このアカウントは Colab のサーバーを使えません";
  return "";
}

function asAssignment(j) {
  const p = j.runtimeProxyInfo;
  if (!j.endpoint || !p || !p.url || !p.token) return null;
  return { endpoint: j.endpoint, url: p.url, token: p.token };
}

// assign: 割り当て済みならそれを、なければ新しく割り当ててもらう
function assign(variant, accel, cb) {
  say("ランタイムを割り当てています…（1 分ほどかかることがあります）");
  const u = assignURL(variant, accel);
  req("GET", u, null, function (err, j) {
    if (err) { cb(err); return; }
    const have = asAssignment(j);
    if (have) { cb(null, have); return; }
    if (!j.token) { cb("Colab の返事が読めません: " + JSON.stringify(j).slice(0, 200)); return; }
    req("POST", u, { "X-Goog-Colab-Token": j.token }, function (err, r, status) {
      if (status === 412) { cb("使っているランタイムが多すぎます（パネルの「ランタイムを解放」）"); return; }
      if (status === 503) { cb((accel || "CPU") + " は、いま空きがありません。別の種類を選んでください"); return; }
      if (err) { cb(err); return; }
      const e = outcomeError(r.outcome);
      if (e) { cb(e); return; }
      const a = asAssignment(r);
      if (!a) { cb("Colab から接続先が返りません: " + JSON.stringify(r).slice(0, 200)); return; }
      cb(null, a);
    });
  });
}

// release: 割り当てられているランタイムを返す（一覧が読めなければ、この拡張が覚えているもの）
function release() {
  lastErr = "";
  req("GET", GAPI + "/v1/assignments", null, function (err, j) {
    let as = (j && j.assignments) || [];
    if (err) as = known().map(function (e) { return { endpoint: e }; });
    if (!as.length) { cur = null; usage = null; say("使っているランタイムはありません"); return; }
    let left = as.length;
    as.forEach(function (a) {
      const u = COLAB + "/tun/m/unassign/" + encodeURIComponent(a.endpoint);
      req("GET", u, null, function (err, t) {
        const fin = function (err) {
          if (err) lastErr = err;
          if (--left === 0) {
            if (!lastErr) radgix.secrets.delete("endpoints");
            cur = null; usage = null;
            radgix.ui.status("");
            say(lastErr ? "" : as.length + " 個のランタイムを解放しました");
            loadInfo();
          }
        };
        if (err) { fin(err); return; }
        req("POST", u, { "X-Goog-Colab-Token": t.token || "" }, function (err) { fin(err); });
      });
    });
  });
}

// ---- 使用率（つないでいる間）

function pollUsage() {
  if (!cur) { polling = false; return; }
  const c = cur;
  radgix.net.fetch({
    url: c.url.replace(/\/$/, "") + "/api/colab/resources", method: "GET", timeoutMs: 15000,
    headers: merge(AGENT, { "X-Colab-Runtime-Proxy-Token": c.token, "Accept": "application/json" }),
  }, function (err, res) {
    if (cur !== c) return;
    if (!err && res.status === 200) {
      try { usage = JSON.parse(res.body.replace(/^\)\]\}'[^\n]*\n/, "")); } catch (e) { usage = null; }
      showStatus();
      radgix.ui.refresh();
    }
    radgix.after(15000, pollUsage);
  });
}

function keepAlive() {
  if (!cur) return;
  req("GET", COLAB + "/tun/m/" + encodeURIComponent(cur.endpoint) + "/keep-alive/", null, function () { });
  radgix.after(5 * 60 * 1000, keepAlive);
}

function startPolling() {
  if (polling) return;
  polling = true;
  pollUsage();
  radgix.after(5 * 60 * 1000, keepAlive);
}

function usageRows() {
  const rows = [];
  if (!usage) return rows;
  const m = usage.memory || {};
  if (m.totalBytes) {
    const used = m.totalBytes - (m.freeBytes || 0);
    rows.push(["RAM", gb(used) + " / " + gb(m.totalBytes) + " GB（" + Math.round(used / m.totalBytes * 100) + "%）"]);
  }
  (usage.gpus || []).forEach(function (g) {
    if (g.gpuUtilization != null) rows.push([(g.name || "GPU") + " 使用率", pct(g.gpuUtilization)]);
    if (g.memoryTotalBytes) rows.push(["GPU メモリ", gb(g.memoryUsedBytes || 0) + " / " + gb(g.memoryTotalBytes) + " GB"]);
  });
  (usage.disks || []).forEach(function (d) {
    const f = d.filesystem || {};
    if (f.totalBytes) rows.push(["ディスク", gb(f.usedBytes || 0) + " / " + gb(f.totalBytes) + " GB"]);
  });
  return rows;
}

function pct(v) { return Math.round(v <= 1 ? v * 100 : v) + "%"; }

function showStatus() {
  if (!cur || !usage) return;
  let s = cur.label.replace("Colab (", "").replace(")", "");
  const g = (usage.gpus || [])[0];
  if (g && g.gpuUtilization != null) s += " GPU " + pct(g.gpuUtilization);
  const m = usage.memory || {};
  if (m.totalBytes) s += " RAM " + gb(m.totalBytes - (m.freeBytes || 0)) + "/" + gb(m.totalBytes) + "GB";
  radgix.ui.status("Colab: " + s);
}

radgix.command("signin", "サインイン", function () { signIn(null); });
radgix.command("signout", "サインアウト", function () { radgix.secrets.delete("token"); info = null; say("サインアウトしました"); });
radgix.command("release", "ランタイムを解放", release);

// よく知られた種類（アカウントで使えるかは、割り当てのときに Colab が決める）
provide("DEFAULT", "");
[["GPU", "T4"], ["GPU", "L4"], ["GPU", "A100"], ["GPU", "H100"], ["TPU", "V5E1"], ["TPU", "V6E1"]].forEach(function (k) { provide(k[0], k[1]); });
radgix.on("start", function () { if (token()) loadInfo(); });

// ---- パネル

function infoRows() {
  if (!info) return [];
  const rows = [];
  const tier = { SUBSCRIPTION_TIER_NONE: "無料", SUBSCRIPTION_TIER_PRO: "Pro", SUBSCRIPTION_TIER_PRO_PLUS: "Pro+" }[info.subscriptionTier] || info.subscriptionTier;
  if (tier) rows.push(["プラン", tier]);
  if (info.paidComputeUnitsBalance != null) rows.push(["コンピューティング ユニット", Number(info.paidComputeUnitsBalance).toFixed(2)]);
  if (info.consumptionRateHourly) rows.push(["いまの消費", Number(info.consumptionRateHourly).toFixed(2) + " / 時間"]);
  const free = info.freeCcuQuotaInfo && Number(info.freeCcuQuotaInfo.remainingTokens);
  if (free && info.consumptionRateHourly > 0) {
    const min = Math.floor(free / 1000 / info.consumptionRateHourly * 60 / 10) * 10;
    rows.push(["無料枠の残り", "約 " + Math.floor(min / 60) + " 時間 " + (min % 60) + " 分"]);
  }
  if (info.assignmentsCount != null) rows.push(["使っているランタイム", String(info.assignmentsCount)]);
  return rows;
}

function kinds(list) {
  const out = [];
  (list || []).forEach(function (a) {
    const v = variantOf(a.variant);
    (a.models || []).forEach(function (m) { out.push(NAMES[v] + " " + String(m).toUpperCase()); });
  });
  return out;
}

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
          { type: "button", id: "reload", text: "更新" },
          { type: "button", id: "release", text: "ランタイムを解放" },
        ] });
      if (cur) {
        kids.push({ type: "separator" }, { type: "heading", text: "つないでいるランタイム: " + cur.label });
        const u = usageRows();
        kids.push(u.length ? { type: "table", header: ["", ""], rows: u } : { type: "text", dim: true, text: "使用率を調べています…" });
      }
      if (infoErr) kids.push({ type: "separator" }, { type: "text", dim: true, text: infoErr });
      if (info) {
        kids.push({ type: "separator" }, { type: "heading", text: "アカウント" }, { type: "table", header: ["", ""], rows: infoRows() });
        const ok = kinds(info.eligibleAccelerators), ng = kinds(info.ineligibleAccelerators);
        kids.push({ type: "text", text: "選べる種類: CPU" + (ok.length ? "、" + ok.join("、") : "") });
        if (ng.length) kids.push({ type: "text", dim: true, text: "このプランでは使えない種類: " + ng.join("、") });
      }
      kids.push(
        { type: "text", dim: true, text: "ノートブックのカーネルで「Colab (GPU T4)」などを選ぶと、その種類のランタイムにつながります。無料版で使える GPU は、ふつう T4 だけです。" },
        { type: "separator" },
        { type: "button", id: "reset", text: "OAuth クライアントを入れ直す" });
    }
    if (state) kids.push({ type: "separator" }, { type: "text", text: state });
    if (lastErr) kids.push({ type: "separator" }, { type: "text", text: "エラー: " + lastErr });
    return { type: "column", children: kids };
  },
  onEvent: function (id, value) {
    if (id === "clientId" && value.trim()) radgix.secrets.set("clientId", value.trim());
    if (id === "clientSecret" && value.trim()) radgix.secrets.set("clientSecret", value.trim());
    if (id === "signin") signIn(null);
    if (id === "signout") { radgix.secrets.delete("token"); info = null; say("サインアウトしました"); }
    if (id === "reload") { lastErr = ""; loadInfo(); }
    if (id === "release") release();
    if (id === "reset") {
      ["clientId", "clientSecret", "token"].forEach(function (k) { radgix.secrets.delete(k); });
      info = null;
      say("");
    }
  },
});
