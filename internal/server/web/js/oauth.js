// 浏览器登录面板（Google / Apple / 邮箱密码 → 回调 URL 入池）。
//
// 从 app.js 拆出来的第三块。这块代码自带定时轮询与超时状态机，和「刷新数据」
// 只是弱耦合（登录成功后调一次 refresh），因此用 initOAuth({refresh}) 注入，
// 避免 oauth.js ⇄ app.js 循环导入。
import { $, copyText } from './dom.js';
import { toast } from './ui.js';
import { api } from './api.js';
import { t } from './i18n.js';

var timer = null, sid = null, deadline = 0;

function stop() {
  if (timer) { clearInterval(timer); timer = null; }
  sid = null;
}

function setStatus(msg) {
  var el = $("#oauthStatus");
  if (!el) return;
  el.__zh = undefined;
  el.textContent = msg;
}

// isNetworkError 判断是否为「请求没拿到响应」（浏览器 TypeError / 超时 / 被中止）。
//
// 这类失败与「服务器回 4xx/5xx」不同：控制台页面跳转、切标签页、系统代理瞬断
// 都会让它出现一次，不能当成登录失败。makeError 统一带 status，网络错误没有。
function isNetworkError(e) {
  return !e || e.status === undefined || e.status === 0;
}

function poll(refresh, retried) {
  if (!sid) return;
  var mySid = sid;
  if (Date.now() > deadline) {
    stop();
    setStatus(t("登录会话已过期，请重新发起。"));
    return;
  }
  api("/admin/api/login/poll", { method: "POST", body: { session_id: sid } }).then(function (r) {
    // 迟到的结果：粘贴/取消已经在别处收尾，不能再用它覆盖终态文案。
    if (sid !== mySid) return;
    if (r.status === "ok") {
      stop();
      $("#oauthPanel").classList.add("hidden");
      toast(t("登录成功：{user}", { user: (r.username || "") + (r.is_pro ? " (Pro)" : "") }), "ok");
      refresh();
    } else if (r.status === "error") {
      stop();
      setStatus(t("登录失败：{msg}", { msg: r.error || t("未知错误") }));
    } else if (r.status === "expired") {
      stop();
      setStatus(t("登录会话已过期，请重新发起。"));
    } else {
      setStatus(t("等待浏览器完成登录…"));
    }
  }).catch(function (e) {
    if (sid !== mySid) return;
    // 网络抖动先重试一次：登录会话在服务端还有 10 分钟，没必要因为一次
    // 连接重置让用户重头再来。
    if (!retried && isNetworkError(e) && Date.now() <= deadline) {
      setTimeout(function () { poll(refresh, true); }, 1000);
      return;
    }
    stop();
    setStatus(t("轮询失败：{msg}", { msg: e.message }));
  });
}

// initOAuth 绑定登录面板上的四个按钮。
export function initOAuth(opts) {
  var refresh = (opts && opts.refresh) || function () {};

  $("#oauthLogin").onclick = function () {
    api("/admin/api/login/start", { method: "POST", body: {} }).then(function (r) {
      stop();
      sid = r.session_id;
      deadline = Date.now() + (r.expires_in || 600) * 1000;
      $("#oauthId").value = r.session_id;
      $("#oauthCallback").value = "";
      // 登录链接是可复制的绝对地址：换浏览器 / 换机器打开都能完成授权。
      var openPath = r.open_url || `/login/open?id=${encodeURIComponent(r.session_id)}`;
      try {
        $("#oauthLink").value = new URL(openPath, location.origin).href;
      } catch {
        $("#oauthLink").value = `${location.origin}${openPath}`;
      }
      setStatus(t("等待浏览器完成登录…"));
      $("#oauthPanel").classList.remove("hidden");
      // 目标是一个固定的相对路径 + 随机会话 id，浏览器新标签页打开。
      $("#oauthForm").submit();
      timer = setInterval(function () { poll(refresh); }, 2000);
    }).catch(function (e) { toast(t("发起登录失败：{msg}", { msg: e.message }), "err"); });
  };

  $("#oauthCopy").onclick = function () {
    var link = String(($("#oauthLink") || {}).value || "").trim();
    if (!link) { toast(t("先发起一次登录，再复制链接"), "err"); return; }
    copyText(link).then(function () {
      toast(t("登录链接已复制"), "ok");
    }).catch(function () {
      var el = $("#oauthLink");
      el.focus();
      el.select();
      toast(t("复制失败，已选中链接，请按 Ctrl+C"), "err");
    });
  };

  $("#oauthCancel").onclick = function () { stop(); $("#oauthPanel").classList.add("hidden"); };

  // 粘贴回调 URL：Docker / 远程部署时浏览器停在 127.0.0.1:<port> 打不开，
  // 地址栏里的 code/state 仍然有效，交给网关兑换并完成入池。
  $("#oauthPaste").onclick = function () {
    var mySid = sid;
    var raw = String(($("#oauthCallback") || {}).value || "").trim();
    if (!raw) { toast(t("先粘贴回调 URL"), "err"); return; }
    if (!sid) { toast(t("登录会话已过期，请重新发起。"), "err"); return; }
    setStatus(t("正在用粘贴的回调兑换…"));
    api("/admin/api/login/callback", { method: "POST", body: { session_id: sid, callback: raw } }).then(function (r) {
      // 粘贴兑换是终态：服务端不论成败都会结束会话（code 一次性、监听关闭），
      // 这里不停轮询的话，2s 后的那次 poll 必然 404，把真实原因盖成
      // 「轮询失败：登录会话不存在或已过期」。
      stop();
      if (r.status === "expired") {
        setStatus(t("登录会话已过期，请重新发起。"));
        return;
      }
      if (r.status !== "ok") {
        setStatus(t("登录失败：{msg}", { msg: r.error || t("未知错误") }));
        return;
      }
      $("#oauthPanel").classList.add("hidden");
      $("#oauthCallback").value = "";
      toast(t("登录成功：{user}", { user: (r.username || "") + (r.is_pro ? " (Pro)" : "") }), "ok");
      refresh();
    }).catch(function (e) {
      if (sid !== mySid) return;
      stop();
      setStatus(t("兑换失败：{msg}", { msg: e.message }));
    });
  };
}
