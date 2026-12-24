"use strict";
(() => {
  const tg = window.Telegram?.WebApp,
    initData = tg?.initData || "",
    root = document.getElementById("app");
  const S = {
    tab: "home",
    queueFilter: 'all',
    queueTypeFilter: 'all',
    search: '',
    feature: null,
    mode: "student",
    modeInitialized: false,
    data: null,
    queue: null,
    schedule: null,
    scheduleView: "day",
    weekSchedule: null,
    scheduleDate: null,
    scheduleError: null,
    scheduleLoading: false,
    busy: false,
    loading: false,
    epoch: 0,
    subjectFilter: '',
    groupInfo: null,
    offline: false,
    loadedAt: null,
    avatars: { me: null },
    avatarLoading: false,
    avatarCheckedAt: 0,
  };
  // Екрани без власної вкладки: куди веде кнопка «Назад».
  const PARENT_TAB = {swaps: 'profile', group: 'profile', schedule: 'home', labs: 'home'};
  let design = null;
  const browserSession = { ready: !!initData, authenticated: false, csrf: null, enabled: false };
  function loginFailureMessage(reason) {
    const messages = {
      client_config: 'Telegram відхилив налаштування входу. Потрібно перевірити Client ID і Client Secret із BotFather у Render.',
      client_mismatch: 'Client ID сервісу не збігається з підтвердженням Telegram. Повідом адміністратора.',
      login_expired: 'Спроба входу завершилась або сервіс перезапустився. Натисніть «Увійти через Telegram» ще раз.',
      browser_changed: 'Поверніться в те саме вікно браузера або PWA, з якого почали вхід, і спробуйте ще раз.',
      code_expired: 'Одноразовий код входу вже недійсний. Почни новий вхід кнопкою нижче.',
      cancelled: 'Підтвердження входу скасовано. Можеш спробувати ще раз.',
      signing_algorithm: 'У BotFather для Telegram Login потрібно вибрати RS256. Повідом адміністратора.',
      signing_key: 'Не вдалося отримати відповідний ключ перевірки Telegram. Спробуйте пізніше.',
      telegram_unavailable: 'Не вдалося зв’язатися з Telegram для завершення входу. Спробуйте за хвилину.',
      server_restarting: 'Сервіс перезапускається. Спробуйте ввійти за хвилину.',
      server_busy: 'Зараз забагато активних входів. Спробуйте пізніше.',
      access_denied: 'Доступ до застосунку обмежений. Зверніться до старости.',
      profile_missing: 'Telegram не повернув потрібний ідентифікатор профілю. Повідом адміністратора.',
      nonce_missing: 'У відповіді Telegram немає захисного підтвердження. Повідом адміністратора.',
      nonce_mismatch: 'Захисне підтвердження входу не збігається. Почни новий вхід.',
      token_expired: 'Підтвердження Telegram прострочилося. Почни новий вхід.',
      token_signature: 'Не вдалося перевірити підпис Telegram. Повідом адміністратора.',
      token_claims: 'Не вдалося перевірити дані підтвердження Telegram. Повідом адміністратора.',
      token_response: 'Telegram повернув неочікувану відповідь. Повідом адміністратора.',
      provider_response: 'Telegram не повернув код підтвердження. Почніть вхід заново.',
      server_error: 'Сервер не зміг завершити вхід. Повідом адміністратора.',
    };
    return Object.hasOwn(messages, reason) ? messages[reason] + ' Код для підтримки: ' + reason + '.'
      : 'Вхід не завершено. Спробуйте ще раз.';
  }
  function authHeaders() {
    return initData ? { Authorization: 'tma ' + initData }
      : { 'X-CSRF-Token': browserSession.csrf || '' };
  }
  const paths = {
    up: 'M12 20V4 M5 11l7-7 7 7',
    down: 'M12 4v16 M5 13l7 7 7-7',
    home: 'M3 11 12 3l9 8 M5 10v11h5v-7h4v7h5V10',
    queues: "M4 4h16v4H4z M4 12h16 M4 17h10 M4 21h7",
    schedule: "M4 5h16v16H4z M8 3v4 M16 3v4 M4 11h16 M8 15h2 M14 15h2 M8 18h2",
    profile: "M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8 M4 21v-2a8 6 0 0 1 16 0v2",
    admin: "M12 3 3 7v6c0 4 9 9 9 9s9-5 9-9V7z M8 12l3 3 5-6",
    arrow: "M5 12h14 M14 7l5 5-5 5",
    refresh:
      "M20 7v5h-5 M4 17v-5h5 M6 7a7 7 0 0 1 12-1l2 6 M4 12l2 6a7 7 0 0 0 12-1",
    back: "M19 12H5 M10 7l-5 5 5 5",
    close: "M6 6l12 12 M18 6 6 18",
    sun: 'M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8 M12 2v2 M12 20v2 M2 12h2 M20 12h2 M5 5l1.5 1.5 M17.5 17.5 19 19 M5 19l1.5-1.5 M17.5 6.5 19 5',
    moon: 'M20 15A9 9 0 0 1 9 4a9 9 0 1 0 11 11Z',
  };
  function icon(name) {
    if (window.PI231Icon && !['home','up','down','sun','moon'].includes(name)) return window.PI231Icon(name);
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    for (const [k, v] of Object.entries({
      viewBox: "0 0 24 24",
      fill: "none",
      stroke: "currentColor",
      "stroke-width": "1.7",
      "stroke-linecap": "round",
      "stroke-linejoin": "round",
      "aria-hidden": "true",
    }))
      svg.setAttribute(k, v);
    const p = document.createElementNS(svg.namespaceURI, "path");
    p.setAttribute("d", paths[name] || paths.arrow);
    svg.append(p);
    return svg;
  }
  function el(tag, attrs = {}, ...children) {
    const node = document.createElement(tag);
    for (const [key, value] of Object.entries(attrs)) {
      if (key === "class") node.className = value;
      else if (key.startsWith("on")) node.addEventListener(key.slice(2), value);
      else if (value !== undefined && value !== null && value !== false)
        node.setAttribute(key, value === true ? "" : String(value));
    }
    for (const child of children.flat(Infinity))
      if (child !== null && child !== undefined && child !== false)
        node.append(
          child instanceof Node
            ? child
            : document.createTextNode(String(child)),
        );
    return node;
  }
  const btn = (text, fn, cls = "button") =>
    el("button", { type: "button", class: cls, onclick: fn }, text);
  const liquidCleanups = [];
  const {attachLiquidLens, installPressOptics} = window.createPI231Optics({el, cleanups: liquidCleanups});
  const small = (text) => el("span", { class: "muted" }, text),
    badge = (text, cls = "") => el("span", { class: "badge " + cls }, text);
  const reference = (row) => ({ entry_id: row.id, revision: row.entry_revision });
  const isAdmin = () => S.mode === "admin" && S.data?.me.is_admin;
  let features;
  let toastTimer;
  function toast(text, error = false) {
    document.getElementById("toast")?.remove();
    clearTimeout(toastTimer);
    const node = el(
      "div",
      {
        id: "toast",
        class: "toast " + (error ? "error" : ""),
        role: error ? "alert" : "status",
      },
      text,
    );
    document.body.append(node);
    toastTimer = setTimeout(() => node.remove(), 6000);
    if (error) tg?.HapticFeedback?.notificationOccurred("error");
  }
  function request(path, data) {
    const url = "/api/miniapp" + path + (path.includes("?") ? "&" : "?") + "mode=" + S.mode;
    const headers = authHeaders();
    const options = { headers, credentials: "same-origin", cache: "no-store", method: "GET" };
    if (data !== undefined) {
      options.method = "POST";
      options.headers = { ...headers, "Content-Type": "application/json" };
      options.body = JSON.stringify(data);
    }
    return fetch(url, options);
  }

  async function fetchBlob(path, fallback) {
    const response = await request(path);
    if (!response.ok) {
      const data = await response.json().catch(() => ({}));
      throw Object.assign(new Error(data.error || fallback), { status: response.status });
    }
    return response.blob();
  }

  async function api(path, data) {
    const response = await request(path, data).catch(() => {
      throw Object.assign(new Error("Немає з’єднання з сервером. Перевірте інтернет і спробуйте ще раз."), { offline: true });
    });
    const result = await response.json().catch(() => ({
      error: "Сервер тимчасово недоступний. Спробуйте ще раз.",
    }));
    if (!response.ok) {
      if (response.status === 401 && !initData) {
        browserSession.authenticated = false;
        browserSession.csrf = null;
        S.data = null;
      }
      const error = new Error(result.error || "Не вдалося виконати запит.");
      error.status = response.status;
      error.code = result.code;
      throw error;
    }
    return result;
  }
  function updateBusy() {
    const refresh = document.querySelector('button[aria-label="Оновити"]');
    if (refresh) refresh.disabled = S.busy || S.loading;
  }
  async function openImage(path) {
    const epoch = S.epoch,
      mode = S.mode;
    const blob = await fetchBlob(path, "Не вдалося відкрити зображення.");
    if (epoch !== S.epoch || mode !== S.mode) return;
    const url = URL.createObjectURL(blob);
    const panel = sheet("Скріншот звернення", "");
    panel.append(
      el("img", {
        src: url,
        alt: "Скріншот, доданий до звернення",
        class: "report-image",
        onload: () => URL.revokeObjectURL(url),
        onerror: () => URL.revokeObjectURL(url),
      }),
    );
  }
  async function download(path, filename) {
    const blob = await fetchBlob(path, "Не вдалося завантажити файл.");
    const url = URL.createObjectURL(blob);
    const link = el("a", { href: url, download: filename });
    document.body.append(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  function avatarImage(kind) {
    return el("img", {
      src: S.avatars[kind],
      alt: "",
      class: "avatar-photo",
      decoding: "async",
      onerror: (event) => {
        event.currentTarget.remove();
        S.avatars[kind] = null;
      },
    });
  }
  function avatarFace(kind, letters) {
    return el(
      "span",
      { class: "avatar-face", "data-avatar-kind": kind },
      el("span", { class: "avatar-initials" }, letters),
      S.avatars[kind] ? avatarImage(kind) : null,
    );
  }
  async function loadAvatars() {
    if (
      !S.data?.me.is_registered ||
      S.avatarLoading ||
      typeof URL === "undefined" ||
      typeof URL.createObjectURL !== "function" ||
      Date.now() - S.avatarCheckedAt < 300000
    )
      return;
    S.avatarLoading = true;
    S.avatarCheckedAt = Date.now();
    try {
      await Promise.allSettled(
        ["me"].map(async (kind) => {
          const response = await fetch(
            "/api/miniapp/avatar/" + kind + "?mode=" + S.mode,
            {
              headers: authHeaders(),
              credentials: "same-origin",
              cache: "no-store",
            },
          );
          if (response.status !== 200) return;
          const blob = await response.blob();
          if (!blob.type.startsWith("image/") || S.fatal) return;
          const previous = S.avatars[kind];
          S.avatars[kind] = URL.createObjectURL(blob);
          // Patch only avatar faces; never rerender an in-progress student/admin form.
          document
            .querySelectorAll('[data-avatar-kind="' + kind + '"]')
            .forEach((face) => {
              face.querySelector("img")?.remove();
              face.append(avatarImage(kind));
            });
          if (previous) URL.revokeObjectURL(previous);
        }),
      );
    } finally {
      S.avatarLoading = false;
    }
  }
  function openFeature(key, force=false, query="") {
    if (S.busy || !features) return;
    if(typeof history!=='undefined'&&typeof location!=='undefined'&&typeof URL!=='undefined'){
      const url=new URL(location.href);
      if(key==='journal'){
        const params=new URLSearchParams(query);
        url.searchParams.set('page','journal');
        for(const name of ['subject','period'])params.has(name)?url.searchParams.set(name,params.get(name)):url.searchParams.delete(name);
        history.replaceState({},'',url);
      }else if(url.searchParams.get('page')==='journal'){
        for(const name of ['page','subject','period'])url.searchParams.delete(name);
        history.replaceState({},'',url);
      }
    }
    if(key==='journal'&&isAdmin()&&!new URLSearchParams(query).has('scope'))query+=(query?'&':'?')+'scope=group';
    return features.open(key,force,query);
  }
  // За замовчуванням тема як у Telegram (світла чи темна); вибір у «Оформленні» має пріоритет.
  const presentation = {theme:'system',accent:'green',reduced:false};
  try {
    const stored = JSON.parse(window.localStorage?.getItem('pi231-appearance') || '{}');
    if(['light','dark','system'].includes(stored.theme)) presentation.theme=stored.theme;
    else { const old=window.localStorage?.getItem('pi231-theme'); if(['light','dark'].includes(old))presentation.theme=old; }
    if(['green','blue','violet','teal','pink','orange'].includes(stored.accent))presentation.accent=stored.accent;
    presentation.reduced=stored.reduced===true;
  } catch (_) {}
  function appearanceSettings(){return {...presentation};}
  function setAppearance(change){
    if(['light','dark','system'].includes(change.theme))presentation.theme=change.theme;
    if(['green','blue','violet','teal','pink','orange'].includes(change.accent))presentation.accent=change.accent;
    if(typeof change.reduced==='boolean')presentation.reduced=change.reduced;
    try {window.localStorage?.setItem('pi231-appearance',JSON.stringify(presentation));}catch(_){}
    theme();
  }
  function theme() {
    const value=presentation.theme==='system'?(tg?.colorScheme || (window.matchMedia?.('(prefers-color-scheme: dark)')?.matches?'dark':'light')):presentation.theme;
    const html=document.documentElement;
    html.dataset.theme=value; html.dataset.accent=presentation.accent;
    html.style.colorScheme=value; html.classList.toggle('reduce-motion',presentation.reduced);
    const color=value==='dark'?'#0f1a17':'#eff4f2';
    document.querySelector?.('meta[name="theme-color"]')?.setAttribute('content',color);
    try {tg?.setHeaderColor?.(color);tg?.setBackgroundColor?.(color);}catch(_){}
    return value;
  }
  async function load() {
    const epoch = ++S.epoch;
    S.loading = true;
    S.scheduleLoading = false;
    render();
    try {
      const data = await api("/bootstrap");
      if (epoch !== S.epoch) return;
      S.data = data;
      if(!S.modeInitialized){
        S.mode=data.me.is_admin?'admin':'student';S.modeInitialized=true;
        if (data.me.is_admin && S.tab === 'queues') S.tab = 'admin';
      }
      if (!data.me.is_admin) {
        S.mode = "student";
        if (S.tab === "admin") S.tab = "queues";
      }
      const sid = S.queue?.id;
      if (sid && data.queues.some(queue => queue.id === sid)) {
        const detail = await api("/queues/" + sid);
        if (epoch !== S.epoch) return;
        S.queue = detail;
      } else if (sid) {
        S.queue = null;
      }
      S.fatal = null;
      S.offline = window.navigator?.onLine === false;
      S.loadedAt = new Date();
    } catch (error) {
      if (epoch === S.epoch && error.offline && S.data) {
        S.offline = true;
      } else if (epoch === S.epoch) {
        S.fatal = error.message;
        S.queue = null;
        if (error.status === 403 && S.mode === "admin") S.mode = "student";
      }
    } finally {
      if (epoch === S.epoch) {
        S.loading = false;
        render();
        if (!S.fatal) void loadAvatars();
      }
    }
  }
  async function openQueue(id) {
    if (S.busy || S.loading) return;
    const epoch = ++S.epoch;
    S.loading = true;
    render();
    try {
      const data = await api("/queues/" + id);
      if (epoch === S.epoch) {
        S.queue = data;
        window.scrollTo(0, 0);
      }
    } catch (error) {
      toast(error.message, true);
    } finally {
      if (epoch === S.epoch) {
        S.loading = false;
        render();
      }
    }
  }
  async function mutate(path, data) {
    if (S.busy) return;
    S.busy = true;
    const locked = Array.from(document.querySelectorAll("button,input,select")).filter(n => !n.disabled);
    locked.forEach(n => (n.disabled = true));
    try {
      const result = await api(path, data);
      closeSheet();
      toast(result.message || "Збережено");
      tg?.HapticFeedback?.notificationOccurred("success");
      await load();
    } catch (error) {
      toast(error.message, true);
      if ([401, 403, 409].includes(error.status) || error.status === 400 && /застар|змінив|оновіть|не записані/i.test(error.message)) {
        closeSheet();
        await load();
      }
    } finally {
      S.busy = false;
      locked.forEach(n => (n.disabled = false));
    }
  }
  function navigate(tab) {
    if (tab === "help" || tab === "journal") {
      openFeature(tab);
      return;
    }
    if (S.busy || (S.loading && !S.scheduleLoading)) return;
    if(typeof history!=='undefined'&&typeof location!=='undefined'){
      const url=new URL(location.href);
      if(url.searchParams.get('page')==='journal'){url.searchParams.delete('page');url.searchParams.delete('subject');url.searchParams.delete('period');history.replaceState({},'',url);}
    }
    S.tab = tab;
    S.feature = null;
    S.queue = null;
    S.fatal = null;
    S.groupInfo = null;
    window.scrollTo(0, 0);
    if (tab === "schedule") loadSchedule();
    else load();
  }
  function goBack() {
    if (S.busy) return;
    if (document.getElementById("sheet")) {
      closeSheet();
      return;
    }
    if (S.feature && features?.back) return features.back();
    if (S.queue || S.feature) return navigate(S.tab);
    if (PARENT_TAB[S.tab]) return navigate(PARENT_TAB[S.tab]);
  }
  function topbar() {
    return design.topbar();
  }
  let navCache = null;
  function bottomnav() {
    const node = design.navigation();
    if (navCache?.node !== node) navCache?.node.remove?.();
    navCache = {node};
    return node;
  }
  function empty(title, text) {
    return el(
      "div",
      { class: "empty" },
      el("div", { class: "empty-icon" }, icon("queues")),
      el("h3", {}, title),
      el("p", {}, text),
    );
  }
  // Екрани з окремих модулів (schedule.js, queue.js) створюються після design.js.
  function loadSchedule(value) { return scheduleScreen.loadSchedule(value); }
  function loadWeek(value) { return scheduleScreen.loadWeek(value); }
  function refreshSchedule() { return scheduleScreen.refreshSchedule(); }
  function schedulePage() { return scheduleScreen.schedulePage(); }
  function queuePage() { return queueScreen.queuePage(); }
  function completionForm(q, own) { return queueScreen.completionForm(q, own); }
  function adminEntryForm(q, row) { return queueScreen.adminEntryForm(q, row); }
  function sectionTitle(title, meta) {
    return el(
      "div",
      { class: "section-heading" },
      el("h2", {}, title),
      small(meta),
    );
  }
  function pairPlanText(queue) {
    const plan = queue?.pair_plan;
    if (!plan?.remaining) return "";
    const [year, month, day] = (plan.finish_date || "").split("-");
    const finish = day ? " · остання пара " + day + "." + month + "." + year : "";
    return "Залишилось пар: " + plan.remaining + finish;
  }
  const consultation = (q) =>
    q.type === "consultation" || q.subject.includes("Курсова");
  const queueTypes = [['all','Усі типи'],['lesson','Звичайні пари'],['consultation','Консультації']];
  function filteredQueues() {
    const query = (S.search || '').trim().toLocaleLowerCase('uk');
    return S.data.queues.filter(q =>
      (S.queueFilter !== 'mine' || q.my_position != null) &&
      (!S.subjectFilter || q.subject === S.subjectFilter) &&
      (S.queueTypeFilter === 'all' || q.type === S.queueTypeFilter) &&
      [q.subject,q.teacher].join(' ').toLocaleLowerCase('uk').includes(query));
  }
  function labText(row) {
    const numbers = row.labs?.length
      ? "ЛР " + row.labs.map((n) => "№" + n).join(", ")
      : row.lab_count
        ? row.lab_count + " лаб."
        : "";
    return [
      numbers,
      row.planned_minutes ? "≈ " + row.planned_minutes + " хв" : "",
    ]
      .filter(Boolean)
      .join(" · ");
  }
  function closeSheet() {
    const panel=document.getElementById("sheet");
    if (!panel) return;
    panel.querySelectorAll('video').forEach(video=>video.pause());
    panel.remove();
    if (!S.queue && !S.feature && !PARENT_TAB[S.tab]) tg?.BackButton?.hide();
  }
  function sheet(title, description) {
    closeSheet();
    const overlay = el("div", { id: "sheet", class: "sheet-overlay" }),
      panel = el(
        "section",
        {
          class: "sheet",
          role: "dialog",
          "aria-modal": "true",
          "aria-label": title,
        },
        el("div", { class: "sheet-handle" }),
      ),
      close = btn(
        icon("close"),
        () => {
          if (!S.busy) closeSheet();
        },
        "icon-button",
      );
    close.setAttribute("aria-label", "Закрити");
    panel.append(
      el("div", { class: "section-heading" }, el("h2", {}, title), close),
      el("p", { class: "muted" }, description),
    );
    overlay.append(panel);
    overlay.addEventListener("click", (event) => {
      if (event.target === overlay && !S.busy) closeSheet();
    });
    document.body.append(overlay);
    tg?.BackButton?.show();
    requestAnimationFrame(() => panel.querySelector("input,button")?.focus());
    return panel;
  }
  function confirmSheet(title, description, fn) {
    const panel = sheet(title, description);
    panel.append(
      btn("Підтвердити", fn, "button primary"),
      btn("Скасувати", closeSheet, "button secondary"),
    );
  }
  async function logout(){
    try {const response=await fetch("/auth/logout",{method:"POST",credentials:"same-origin",headers:authHeaders()});if(!response.ok)throw new Error("Не вдалося вийти. Оновіть сторінку.");location.reload();}catch(error){toast(error.message,true);}
  }
  function registrationPage() {
    const name = el("input", {
        required: true,
        maxlength: 100,
        autocomplete: "name",
        placeholder: "Прізвище та ім’я",
        "aria-label": "Прізвище та ім’я",
      }),
      error = el("p", { class: "notice error", role: "alert", hidden: true }),
      submit = el(
        "button",
        { type: "submit", class: "button primary" },
        "Зареєструватися",
      ),
      form = el(
        "form",
        { class: "action-stack" },
        el("label", { class: "field" }, "Прізвище та ім’я", name),
        error,
        submit,
      );
    form.addEventListener("submit", async (event) => {
      event.preventDefault();
      if (S.busy) return;
      S.busy = true;
      submit.disabled = true;
      submit.textContent = "Реєструємо…";
      error.hidden = true;
      try {
        await api("/register", { full_name: name.value.trim() });
        await load();
      } catch (err) {
        error.textContent = err.message;
        error.hidden = false;
      } finally {
        S.busy = false;
        submit.disabled = false;
        submit.textContent = "Зареєструватися";
      }
    });
    return design.accessPage(
      el("div", {class: "access-actions"},
        el("h2", {}, "Ви тут уперше"),
        el("p", {}, "Вкажіть прізвище та ім’я, щоб знайти ваш запис у групі."),
        form),
    );
  }
  const studentProfiles=new Map();
  function enrichStudents(roster) {
    roster.disposeProfiles?.();
    let disposed=false, observer;
    const urls=[];
    roster.disposeProfiles=()=>{disposed=true;observer?.disconnect();urls.splice(0).forEach(url=>URL.revokeObjectURL(url));};
    liquidCleanups.push(roster.disposeProfiles);
    const waiting=[];let running=0;
    const alive=node=>!disposed&&isAdmin()&&node.isConnected;
    async function show(node) {
      const id=node.dataset.studentId,telegram=node.dataset.telegramId,key=id+':'+telegram;
      if(!alive(node)||Number(telegram)<=0)return;
      const label=node.querySelector('.student-username');
      try {
        let cached=studentProfiles.get(key);
        if(!cached||cached.until<Date.now()) {
          cached={value:await api('/admin/users/'+encodeURIComponent(id)+'/telegram'),until:Date.now()+300000};
          if(!alive(node))return;
          studentProfiles.set(key,cached);
          if(studentProfiles.size>64)studentProfiles.delete(studentProfiles.keys().next().value);
        }
        if(!alive(node))return;
        const profile=cached.value;
        label.textContent=profile.username?'@'+profile.username:profile.username_available?'Username не задано':'Профіль недоступний';
        if(profile.has_photo){
          const response=await fetch('/api/miniapp/admin/users/'+encodeURIComponent(id)+'/avatar?mode=admin',{headers:authHeaders(),credentials:'same-origin',cache:'no-store'});
          if(response.status!==200||!response.headers.get('content-type')?.startsWith('image/'))return;
          const blob=await response.blob();
          if(!alive(node))return;
          const url=URL.createObjectURL(blob);urls.push(url);
          const image=el('img',{src:url,alt:'',loading:'lazy'});
          image.addEventListener('error',()=>image.remove(),{once:true});
          node.querySelector('.student-avatar').append(image);
        }
      }catch(error){
        if(!disposed && [401,403].includes(error.status)){studentProfiles.clear();if(S.data)S.fatal=error.message;render();return;}
        if(alive(node))label.textContent='Профіль недоступний';
      }
    }
    function drain(){while(running<3&&waiting.length&&!disposed){const node=waiting.shift();running++;show(node).finally(()=>{running--;drain();});}}
    window.requestAnimationFrame(()=>{
      if(disposed)return;
      const nodes=[...roster.querySelectorAll('.student-identity')];
      if(window.IntersectionObserver){observer=new IntersectionObserver(entries=>{for(const entry of entries)if(entry.isIntersecting){observer.unobserve(entry.target);waiting.push(entry.target);}drain();},{rootMargin:'150px'});nodes.forEach(node=>observer.observe(node));}
      else {waiting.push(...nodes);drain();}
    });
  }
  // Попередження про застарілі дані видно на кожному екрані, привітання — лише на головній.
  function headerNodes() {
    if (!S.data?.me.name || (!initData && !browserSession.authenticated)) return [];
    const time = S.loadedAt?.toLocaleTimeString('uk-UA', { hour: '2-digit', minute: '2-digit' });
    return [
      S.offline ? el('div', { class: 'stale', role: 'status' },
        el('span', {}, 'Немає з’єднання.' + (time ? ' Показано дані на ' + time + '.' : '')),
        btn('Оновити', () => load(), 'text-button')) : null,
      S.tab === 'home' && !S.feature && !S.queue ? topbar() : null,
    ].filter(Boolean);
  }
  function render() {
    liquidCleanups.splice(0).forEach((cleanup) => cleanup());
    if(!isAdmin())studentProfiles.clear();
    if (navCache) navCache.node.hidden = !S.data || (!initData && !browserSession.authenticated);
    // Keep navigation connected: detaching its lens cancels CSS interpolation.
    if (root.removeChild && navCache?.node.parentNode === root) {
      [...root.children].forEach(node => { if (node !== navCache.node) root.removeChild(node); });
      headerNodes().forEach(node => root.insertBefore(node, navCache.node));
    } else root.replaceChildren(...headerNodes());
    if (!initData && !browserSession.authenticated) {
      root.append(
        design.loginPage(),
      );
      return;
    }
    if (S.fatal) {
      root.append(
        el(
          "main",
          {},
          empty("Не вдалося завантажити", S.fatal),
          btn(
            "Спробувати знову",
            () =>
              S.feature
                ? features.open(S.feature)
                : S.tab === "schedule"
                  ? refreshSchedule()
                  : load(),
            "button primary",
          ),
        ),
      );
      return;
    }
    if (!S.data) {
      root.append(
        el(
          "div",
          { class: "loading", role: "status" },
          el("span", { class: "spinner" }),
          "Завантажуємо…",
        ),
      );
      return;
    }
    if (S.data.me.is_registered === false) {
      root.append(registrationPage());
      return;
    }
    const page = S.feature
        ? (S.feature==='help' ? design.helpPage() : features.page(S.feature))
        : S.queue
          ? queuePage()
          : S.tab === "schedule"
            ? schedulePage()
            : S.tab === "swaps"
            ? design.swapsPage()
            : S.tab === "labs"
            ? design.labsPage()
            : S.tab === "group"
            ? design.groupPage()
            : S.tab === "profile"
              ? design.profilePage()
              : S.tab === "admin" && isAdmin()
                ? design.adminPage()
                : S.tab === 'home' ? design.homePage() : design.queuesPage();
    design.decorate(page);
    const nav = bottomnav();
    if (root.insertBefore && nav.parentNode === root) root.insertBefore(page, nav);
    else root.append(page, nav);
    root.classList.toggle("is-loading", S.loading && !S.scheduleLoading);
    if (S.loading)
      root.append(
        el("div", {
          class: "progress",
          role: "status",
          "aria-label": "Оновлюю дані",
        }),
      );
    installPressOptics(root);
    if (tg?.BackButton) {
      S.queue || S.feature || PARENT_TAB[S.tab] || document.getElementById("sheet")
        ? tg.BackButton.show()
        : tg.BackButton.hide();
    }
  }
  features = window.createPI231Features?.({
    S,
    el,
    btn,
    small,
    badge,
    icon,
    api,
    toast,
    sheet,
    closeSheet,
    mutate,
    load,
    navigate,
    isAdmin,
    render,
    download,
    openQueue,
    openImage,
    updateBusy,
    enrichStudents,
    pairPlanText,
  });
  design = window.createPI231Design({S, el, btn, small, api, sheet, closeSheet, navigate, goBack, openFeature, openQueue,
    avatarFace, consultation, labText, pairPlanText, isAdmin, render, toast, appearanceSettings, setAppearance,
    mutate, load, logout, completionForm, adminEntryForm, confirmSheet, reference, download, browserSession, loginFailureMessage, initData, filteredQueues, queueTypes});
  const scheduleScreen = window.createPI231Schedule({S, api, attachLiquidLens, badge, btn, design, el, empty, goBack, render, sectionTitle, small});
  const queueScreen = window.createPI231Queue({S, badge, btn, closeSheet, confirmSheet, consultation, design, el, features,
    icon, isAdmin, labText, mutate, reference, sheet, small, tg, toast});
  window.matchMedia?.('(prefers-color-scheme: dark)')?.addEventListener?.('change',()=>{if(presentation.theme==='system')theme();});
  async function openInitialFeature() {
    if (S.fatal || !S.data?.me.is_registered) return;
    const params = new URLSearchParams(location.search);
    if (params.get('page') === 'journal') {
      await openFeature('journal',false,'?'+new URLSearchParams([...params].filter(([key])=>['subject','period'].includes(key))).toString());
      return;
    }
  }
  window.addEventListener?.('popstate',()=>{
    if(!S.data?.me.is_registered||S.busy)return;
    const params=new URLSearchParams(location.search);
    if(params.get('page')==='journal')void openInitialFeature();
    else navigate('home');
  });
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && !S.busy) closeSheet();
  });
  window.setInterval(() => {features?.tick?.();design.tick();}, 1000);
  window.setInterval(() => {
    if(document.visibilityState === 'visible' && S.queue && !S.busy && !S.loading && !document.querySelector('.sheet')) void load();
  }, 15000);
  function refreshVisibleSchedule() {
    if (document.visibilityState === 'visible' && S.tab === 'schedule' &&
        !S.feature && !S.queue && !S.busy && !S.loading && !document.getElementById('sheet')) {
      void refreshSchedule();
    }
  }
  window.setInterval(refreshVisibleSchedule, 60000);
  window.addEventListener?.('offline', () => { if (S.data) { S.offline = true; if (!document.getElementById('sheet') && !S.feature) render(); } });
  window.addEventListener?.('online', () => { if (S.offline && !S.busy && !S.feature && !document.getElementById('sheet')) void load(); });
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState !== 'visible') return;
    features?.tick?.();
    if (S.busy || S.loading || document.querySelector('.sheet')) return;
    if (S.queue || (!S.feature && ['home', 'admin', 'queues'].includes(S.tab))) {
      if (S.data) void load();
    } else refreshVisibleSchedule();
  });
  theme();
  tg?.onEvent?.("themeChanged", theme);
  tg?.BackButton?.onClick(goBack);
  tg?.ready();
  tg?.expand();
  render();
  async function startApp() {
    if (!initData) {
      try {
        const response = await fetch('/auth/session', { credentials: 'same-origin', cache: 'no-store' });
        if (!response.ok) throw new Error('Session unavailable');
        const session = await response.json();
        browserSession.authenticated = session.authenticated === true;
        browserSession.csrf = session.csrf;
        browserSession.enabled = session.login_enabled === true;
      } catch (_) {
        browserSession.enabled = true;
      }
      browserSession.ready = true;
      render();
    }
    if (initData || browserSession.authenticated) await load().then(openInitialFeature);
  }
  void startApp();
})();
