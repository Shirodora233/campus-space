(() => {
  let token = localStorage.getItem("campus_token") || "";
  let currentUser = null;
  let isRegisterMode = false;

  const $ = (id) => document.getElementById(id);
  const toastEl = $("toast");
  let toastTimer = null;

  function showToast(msg) {
    toastEl.textContent = msg;
    toastEl.classList.add("show");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toastEl.classList.remove("show"), 2600);
  }

  async function api(url, opts = {}) {
    const headers = Object.assign({ "Content-Type": "application/json" }, opts.headers || {});
    if (token) headers.Authorization = `Bearer ${token}`;
    const res = await fetch(url, { ...opts, headers });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
    return { data, pod: res.headers.get("X-Pod-Name") || data.pod || "" };
  }

  // Date default = today
  const today = new Date().toISOString().slice(0, 10);
  $("filter-date").value = today;

  // Theme Toggle
  const metaScheme = document.querySelector('meta[name="color-scheme"]');
  $("theme-btn").addEventListener("click", () => {
    const sys = window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
    let stored = null;
    try { stored = localStorage.getItem("color-scheme"); } catch {}
    const rendered = stored || sys;
    const target = rendered === "dark" ? "light" : "dark";
    if (target === sys) {
      try { localStorage.removeItem("color-scheme"); } catch {}
      metaScheme.content = "light dark";
    } else {
      try { localStorage.setItem("color-scheme", target); } catch {}
      metaScheme.content = target;
    }
  });

  // Tab Navigation
  const tabs = document.querySelectorAll(".tab-btn[data-tab]");
  tabs.forEach((btn) => {
    btn.addEventListener("click", () => {
      const target = btn.dataset.tab;
      tabs.forEach((b) => b.setAttribute("aria-pressed", String(b === btn)));
      ["spaces", "mine", "cloud"].forEach((p) => {
        $(`panel-${p}`).hidden = p !== target;
      });
      if (target === "mine") loadMineAndNotifications();
      if (target === "cloud") runHealthChecks();
    });
  });

  // Auth Rendering & Flow
  function renderUserBox() {
    const box = $("user-box");
    if (currentUser) {
      box.innerHTML = `
        <span class="badge">${currentUser.display_name} (${currentUser.username})</span>
        <button type="button" id="logout-btn" class="btn-ghost">退出</button>
      `;
      $("logout-btn").addEventListener("click", async () => {
        try { await api("/api/auth/logout", { method: "POST" }); } catch {}
        token = "";
        currentUser = null;
        localStorage.removeItem("campus_token");
        renderUserBox();
        showToast("已退出登录");
      });
    } else {
      box.innerHTML = `<button type="button" id="open-auth-btn" class="btn-primary">登录 / 注册</button>`;
      $("open-auth-btn").addEventListener("click", () => $("auth-dialog").showModal());
    }
  }

  $("open-auth-btn").addEventListener("click", () => $("auth-dialog").showModal());

  $("fill-demo-btn").addEventListener("click", () => {
    $("auth-username").value = "20230001";
    $("auth-password").value = "123456";
    if (isRegisterMode) $("toggle-register-btn").click();
  });

  $("toggle-register-btn").addEventListener("click", () => {
    isRegisterMode = !isRegisterMode;
    $("auth-display-label").hidden = !isRegisterMode;
    $("auth-display").hidden = !isRegisterMode;
    $("auth-submit-btn").textContent = isRegisterMode ? "注册并登录" : "立即登录";
    $("toggle-register-btn").textContent = isRegisterMode ? "已有账号？去登录" : "切换到注册新账号";
    $("auth-error").textContent = "";
  });

  $("auth-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    $("auth-error").textContent = "";
    const endpoint = isRegisterMode ? "/api/auth/register" : "/api/auth/login";
    const body = {
      username: $("auth-username").value.trim(),
      password: $("auth-password").value,
      display_name: $("auth-display").value.trim()
    };
    try {
      const { data } = await api(endpoint, { method: "POST", body: JSON.stringify(body) });
      token = data.token;
      currentUser = data.user;
      localStorage.setItem("campus_token", token);
      renderUserBox();
      $("auth-dialog").close();
      showToast(`欢迎回来，${currentUser.display_name}（由 ${data.pod} 鉴权）`);
      loadMineAndNotifications();
    } catch (err) {
      $("auth-error").textContent = err.message;
    }
  });

  async function restoreSession() {
    if (!token) return;
    try {
      const { data } = await api("/api/auth/me");
      currentUser = data.user;
    } catch {
      token = "";
      localStorage.removeItem("campus_token");
    }
    renderUserBox();
  }

  // Load Stats & Spaces
  async function loadStats() {
    try {
      const { data } = await api("/api/core/stats");
      $("stat-spaces").textContent = data.total_spaces;
      $("stat-seats").textContent = data.total_seats;
      $("stat-active").textContent = data.active_reservations;
    } catch {}
  }

  async function loadSpaces() {
    const date = $("filter-date").value || today;
    const slot = $("filter-slot").value;
    const cat = $("filter-category").value;
    const qs = new URLSearchParams({ date, slot, category: cat });
    try {
      const { data } = await api(`/api/core/spaces?${qs}`);
      $("stat-pod").textContent = `${data.pod} · Redis ${data.cache}`;
      const grid = $("spaces-grid");
      grid.innerHTML = data.spaces.map((s) => {
        const pct = s.capacity > 0 ? Math.round((s.booked / s.capacity) * 100) : 0;
        const full = s.available <= 0;
        return `
          <article class="space-card">
            <div class="space-head">
              <div>
                <h3 class="space-title">${s.name}</h3>
                <p class="space-meta">${s.building} · 编号 ${s.code}</p>
              </div>
              <span class="badge">${s.category}</span>
            </div>
            <p class="space-meta">${s.facilities}</p>
            <div class="seat-bar-wrap" aria-label="预约占用率 ${pct}%">
              <div class="seat-bar" style="width:${pct}%"></div>
            </div>
            <div class="space-foot">
              <span class="seat-count">剩余 <strong>${s.available}</strong> / ${s.capacity} 席</span>
              <button type="button" class="btn-primary book-trigger"
                data-id="${s.id}" data-name="${s.name}" ${full ? "disabled" : ""}>
                ${full ? "已约满" : "立即预约"}
              </button>
            </div>
          </article>
        `;
      }).join("");

      grid.querySelectorAll(".book-trigger").forEach((btn) => {
        btn.addEventListener("click", () => {
          if (!currentUser) {
            showToast("请先登录账号后再预约（可使用演示账号一键填入）");
            $("auth-dialog").showModal();
            return;
          }
          $("book-space-id").value = btn.dataset.id;
          $("book-space-info").textContent = `场地：${btn.dataset.name} ｜ 日期：${$("filter-date").value} ｜ 时段：${$("filter-slot").value}`;
          $("book-dialog").showModal();
        });
      });
    } catch (err) {
      $("spaces-grid").innerHTML = `<p class="error-text">加载场地失败：${err.message}</p>`;
    }
  }

  $("book-cancel-btn").addEventListener("click", () => $("book-dialog").close());
  $("book-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    try {
      const { data } = await api("/api/core/reservations", {
        method: "POST",
        body: JSON.stringify({
          space_id: Number($("book-space-id").value),
          reserve_date: $("filter-date").value,
          time_slot: $("filter-slot").value,
          purpose: $("book-purpose").value.trim()
        })
      });
      $("book-dialog").close();
      showToast(`${data.message} (Pod: ${data.pod})`);
      await Promise.all([loadSpaces(), loadStats()]);
    } catch (err) {
      showToast(err.message);
    }
  });

  $("refresh-spaces-btn").addEventListener("click", () => { loadSpaces(); loadStats(); });
  $("filter-date").addEventListener("change", loadSpaces);
  $("filter-slot").addEventListener("change", loadSpaces);
  $("filter-category").addEventListener("change", loadSpaces);

  // Load My Reservations + Worker Notifications
  async function loadMineAndNotifications() {
    const resList = $("reservations-list");
    if (!currentUser) {
      resList.innerHTML = `<p class="muted">登录后查看您的个人预约记录。</p>`;
    } else {
      try {
        const { data } = await api("/api/core/reservations");
        if (!data.reservations.length) {
          resList.innerHTML = `<p class="muted">暂无预约记录，快去选择一个自习室吧！</p>`;
        } else {
          resList.innerHTML = data.reservations.map((r) => `
            <div class="list-item">
              <div>
                <strong>${r.space_name}</strong>
                <small>${r.reserve_date} ${r.time_slot} · ${r.purpose} · 状态：${r.status === "confirmed" ? "已确认" : "已取消"}</small>
              </div>
              ${r.status === "confirmed" ? `<button type="button" class="btn-danger cancel-btn" data-id="${r.id}">取消</button>` : `<span class="badge">已取消</span>`}
            </div>
          `).join("");
          resList.querySelectorAll(".cancel-btn").forEach((b) => {
            b.addEventListener("click", async () => {
              try {
                await api(`/api/core/reservations/${b.dataset.id}`, { method: "DELETE" });
                showToast("预约已取消，异步通知已推送");
                await Promise.all([loadMineAndNotifications(), loadSpaces(), loadStats()]);
              } catch (err) { showToast(err.message); }
            });
          });
        }
      } catch (err) {
        resList.innerHTML = `<p class="error-text">${err.message}</p>`;
      }
    }

    const notifList = $("notifications-list");
    try {
      const { data } = await api("/api/worker/notifications");
      $("worker-pod-badge").textContent = data.pod;
      if (!data.notifications.length) {
        notifList.innerHTML = `<p class="muted">暂无异步通知事件，完成一次预约即可看到 worker-svc 消费记录。</p>`;
      } else {
        notifList.innerHTML = data.notifications.map((n) => `
          <div class="list-item">
            <div>
              <strong>${n.message}</strong>
              <small>消费节点：${n.handled_by_pod} · ${new Date(n.created_at).toLocaleString()}</small>
            </div>
          </div>
        `).join("");
      }
    } catch (err) {
      notifList.innerHTML = `<p class="error-text">${err.message}</p>`;
    }
  }
  $("refresh-mine-btn").addEventListener("click", loadMineAndNotifications);

  // Cloud-Native Demo Tab
  $("lb-test-btn").addEventListener("click", async () => {
    const out = $("lb-result");
    out.textContent = "正在并发发送 12 次请求到 core-svc…";
    const counts = {};
    await Promise.all(Array.from({ length: 12 }, async () => {
      try {
        const { data } = await api("/api/core/health");
        counts[data.pod] = (counts[data.pod] || 0) + 1;
      } catch {}
    }));
    const entries = Object.entries(counts);
    out.innerHTML = entries.map(([pod, cnt]) => {
      const pct = Math.round((cnt / 12) * 100);
      return `
        <div class="pod-row">
          <div class="pod-row-top"><span>${pod}</span><span>${cnt} / 12 次 (${pct}%)</span></div>
          <div class="seat-bar-wrap"><div class="seat-bar" style="width:${pct}%"></div></div>
        </div>
      `;
    }).join("") || "请求失败";
  });

  async function runHealthChecks() {
    const endpoints = [
      ["auth-svc", "/api/auth/health"],
      ["core-svc", "/api/core/health"],
      ["worker-svc", "/api/worker/health"]
    ];
    const items = await Promise.all(endpoints.map(async ([name, url]) => {
      try {
        const t0 = performance.now();
        const { data } = await api(url);
        const ms = Math.round(performance.now() - t0);
        return `<li>✅ <strong>${name}</strong>：运行正常 · Pod <code>${data.pod}</code> · 延迟 ${ms}ms</li>`;
      } catch (err) {
        return `<li>❌ <strong>${name}</strong>：异常 (${err.message})</li>`;
      }
    }));
    $("health-list").innerHTML = items.join("");
  }
  $("health-check-btn").addEventListener("click", runHealthChecks);

  $("burst-cpu-btn").addEventListener("click", async () => {
    $("stress-output").textContent = "正在发送 20 次 CPU 计算请求至 core-svc...";
    const pods = new Set();
    const t0 = performance.now();
    await Promise.all(Array.from({ length: 20 }, async () => {
      try {
        const { data } = await api("/api/core/stress?rounds=40000");
        pods.add(data.pod);
      } catch {}
    }));
    const elapsed = Math.round(performance.now() - t0);
    $("stress-output").textContent = `完成 20 次计算压测，耗时 ${elapsed}ms，参与处理的 Pod：${Array.from(pods).join(", ")}`;
  });

  // Fallback for browsers without <dialog closedby="any">
  if (!("closedBy" in HTMLDialogElement.prototype)) {
    const outside = (e, d) => {
      const r = d.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    document.querySelectorAll('dialog[closedby="any"]').forEach((d) => {
      let downOut = false;
      d.addEventListener("pointerdown", (e) => { downOut = outside(e, d); });
      d.addEventListener("pointerup", (e) => { if (downOut && outside(e, d)) d.close(); });
    });
  }

  // Initial load
  restoreSession().then(() => {
    loadStats();
    loadSpaces();
  });
})();
