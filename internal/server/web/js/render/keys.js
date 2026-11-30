// 网关密钥渲染。

import { $, mk, cell, row, pill, emptyRow, menuToggle, openMenu, copyText } from '../dom.js';
import { t, translateDom } from '../i18n.js';
import { fmtTime } from '../format.js';
import { sortCopy, sortState } from '../table.js';
import { keyOp, keySetGroup, keyReveal } from '../actions.js';
import { confirmDialog, promptDialog, secretDialog } from '../dialog.js';
import { toast } from '../ui.js';

export function keyMenu(k){
  var m = menuToggle("操作");
  m.addEventListener("click", function(ev){
    ev.stopPropagation();
    openMenu(m, [
      { label: k.enabled ? "停用" : "启用", fn: function(){ keyOp("toggle", k.key); } },
      { label: "改绑分组", fn: function(){
        promptDialog({
          title: t("改绑分组"),
          label: t("密钥绑定的分组（留空=全部）"),
          value: k.group || "",
          okText: t("保存")
        }).then(function(g){
          if (g === null) return;
          // 列表里是脱敏 Key；服务端 resolveKeyRef 能认出掩码形式。
          keySetGroup(k.key, String(g).trim());
        });
      }},
      { sep: true },
      { label: "删除", danger: true, fn: function(){
        confirmDialog({
          title: t("删除密钥"),
          message: t("确定删除该密钥？"),
          danger: true
        }).then(function(ok){
          if (ok) keyOp("key", k.key);
        });
      }}
    ]);
  });
  return m;
}

// keyCell 渲染单条密钥：默认展示脱敏值，提供行内「显示/隐藏」与一键「复制」。
// 完整密钥只在用户点击后通过 POST action=reveal 按需取回，并仅缓存在本行闭包里，
// 下次 refresh 重绘时自动恢复脱敏态。
function keyCell(k){
  var td = cell("");
  var wrap = mk("div", "key-cell");
  var val = mk("span", "mono key-val", k.key || "");
  var revealed = "";
  var shown = false;

  function fetchFull(){
    if (revealed) return Promise.resolve(revealed);
    return keyReveal(k.key).then(function(full){
      if (full) revealed = full;
      return revealed;
    });
  }

  var toggleBtn = mk("button", "btn-mini", t("显示"));
  toggleBtn.type = "button";
  toggleBtn.setAttribute("aria-pressed", "false");
  toggleBtn.addEventListener("click", function(ev){
    ev.stopPropagation();
    if (shown) {
      shown = false;
      val.textContent = k.key || "";
      toggleBtn.textContent = t("显示");
      toggleBtn.setAttribute("aria-pressed", "false");
      return;
    }
    toggleBtn.disabled = true;
    fetchFull().then(function(full){
      toggleBtn.disabled = false;
      if (!full) return;
      shown = true;
      val.textContent = full;
      toggleBtn.textContent = t("隐藏");
      toggleBtn.setAttribute("aria-pressed", "true");
    });
  });

  var copyBtn = mk("button", "btn-mini", t("复制"));
  copyBtn.type = "button";
  copyBtn.addEventListener("click", function(ev){
    ev.stopPropagation();
    copyBtn.disabled = true;
    fetchFull().then(function(full){
      copyBtn.disabled = false;
      if (!full) return;
      return copyText(full).then(function(){
        toast(t("密钥已复制"), "ok");
      }).catch(function(){
        // 非 HTTPS 环境剪贴板被拒时退回到可手动 Ctrl+C 的弹窗，不让用户卡死。
        secretDialog({
          title: t("查看完整密钥"),
          message: t("复制失败，请手动复制下方完整密钥。"),
          secret: full
        });
      });
    });
  });

  wrap.append(val, toggleBtn, copyBtn);
  td.appendChild(wrap);
  return td;
}

export function renderKeys(d){
  var tb = $("#keys");
  tb.textContent = "";
  var keys = sortCopy(d.keys || [], sortState.keys, {
    key: function(k){ return k.key || ""; },
    name: function(k){ return k.name || ""; },
    group: function(k){ return k.group || ""; },
    enabled: function(k){ return k.enabled ? 1 : 0; },
    requests: function(k){ return k.requests || 0; },
    created: function(k){ return k.created_at || 0; },
    last_used: function(k){ return k.last_used || 0; }
  });
  if (!keys.length) {
    tb.appendChild(emptyRow(8, "暂无密钥（未签发时 /v1 允许无密钥调用）"));
    return;
  }
  keys.forEach(function(k){
    var st = cell("");
    st.appendChild(pill(k.enabled ? "启用" : "停用", k.enabled ? "ok" : ""));
    var ops = cell("");
    ops.appendChild(keyMenu(k));
    tb.appendChild(row([
      keyCell(k), cell(k.name), cell(k.group || t("全部"), "mono"), st,
      cell(k.requests, "mono"), cell(fmtTime(k.created_at), "muted"),
      cell(fmtTime(k.last_used), "muted"), ops
    ]));
  });
  translateDom(tb);
}
