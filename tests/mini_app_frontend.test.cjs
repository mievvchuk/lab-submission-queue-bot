const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");

// Minimal DOM values let us test asynchronous UI state without a browser or Telegram.
class Element {
  constructor(tag = "") {
    this.tag = tag;
    this.children = [];
    this.attrs = {};
    this.classList = { add() {}, remove() {}, toggle() {}, contains: name => String(this.className || '').split(' ').includes(name) };
    this.style = { setProperty() {} };
  }
  append(...items) {
    this.children.push(...items);
  }
  replaceChildren(...items) {
    this.children = items;
  }
  setAttribute(key, value) {
    this.attrs[key] = value;
    if(key==='value') this.value=value;
    if(key.startsWith('data-')){this.dataset||={};this.dataset[key.slice(5)]=value;}
  }
  remove() {}
  querySelectorAll(selector) {
    return allNodes(this).filter(n=>selector==='[data-page]'?n.attrs['data-page']!==undefined:selector.startsWith('.')?String(n.className||n.attrs.class||'').split(' ').includes(selector.slice(1)):n.tag===selector);
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0]||null; }
  addEventListener(type, callback) {
    this.listeners ||= {};
    this.listeners[type] = callback;
  }
  removeAttribute(key) {
    delete this.attrs[key];
  }
  getBoundingClientRect() {
    return { left: 0, width: 1 };
  }
  get textContent() {
    return this.children
      .map((c) => (c instanceof Element ? c.textContent : String(c)))
      .join(" ");
  }
}
// The first argument is kept for older call sites; design.js is always loaded now.
function setup(_design = true, featureStub = null) {
  const root = new Element("root");
  const context = vm.createContext({
    Node: Element,
    window: {
      Telegram: { WebApp: { initData: "signed-test-data" } },
      scrollTo() {},
    },
    document: {
      getElementById: () => root,
      createElement: (tag) => new Element(tag),
      createElementNS: (_, tag) => new Element(tag),
      createTextNode: (text) => text,
    },
    fetch: async () => {
      throw new Error("Set the expected transport in this test");
    },
    URLSearchParams,
    Date,
    setTimeout,
    clearTimeout,
  });
  const source = fs.readFileSync(
    path.join(__dirname, "../queue_bot/mini_app/static/app.js"),
    "utf8",
  );
  // design.js is part of the shell: every screen is rendered by it.
  for (const file of ['optics.js', 'schedule.js', 'queue.js', 'home.js', 'join.js', 'help.js'])
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../queue_bot/mini_app/static', file), 'utf8'), context);
  vm.runInContext(fs.readFileSync(
    path.join(__dirname, '../queue_bot/mini_app/static/design.js'), 'utf8'), context);
  const createDesign=context.window.createPI231Design;
  // Let interaction tests render just their page instead of the whole shell.
  context.window.createPI231Design=hooks=>createDesign({...hooks,render:()=>context.appTest.rerender()});
  if (featureStub) context.window.createPI231Features = () => featureStub;
  // Export the existing closure only in this VM; production contains no test hooks.
  vm.runInContext(
    source.slice(0, source.indexOf('  document.addEventListener("keydown"')) +
      "\nthis.appTest = {S, design, load, openInitialFeature, loadSchedule, loadWeek, navigate, adminPage:()=>design.adminPage(), topbar, profilePage:()=>design.profilePage(), loadAvatars, homePage:()=>design.homePage(), bottomnav, queuePage, queuesPage:()=>design.queuesPage(), rerender:()=>render(), setRender: fn => {render=fn;}, loginFailureMessage, attachLiquidLens: typeof attachLiquidLens === 'function' ? attachLiquidLens : null, installPressOptics: typeof installPressOptics === 'function' ? installPressOptics : null};\n})();",
    context,
  );
  const app = context.appTest;
  app.S.data = {
    today: "2026-10-30",
    me: { name: "Тест Студент", is_admin: true },
    queues: [],
    swaps: [],
  };
  app.S.tab = "schedule";
  return { app, context, root };
}
const result = (data, status = 200) => ({
  ok: status === 200,
  status,
  json: async () => data,
});


test('journal launch link opens the exact feature after authenticated bootstrap',async()=>{
  const calls=[];
  const {app,context}=setup(false,{open:async key=>calls.push(key)});
  context.location={search:'?page=journal'};
  app.S.data.me.is_registered=true;
  await app.openInitialFeature();
  assert.deepEqual(calls,['journal']);
  assert.equal(app.S.mode,'student');
});

test('launch links require registration and ignore arbitrary feature names and old poll links',async()=>{
  const calls=[];
  const {app,context}=setup(false,{open:async key=>calls.push(key)});
  context.location={search:'?page=journal'};
  app.S.data.me.is_registered=false;
  await app.openInitialFeature();
  assert.deepEqual(calls,[]);
  app.S.data.me.is_registered=true;
  app.S.fatal='Потрібно повторити вхід';
  await app.openInitialFeature();
  assert.deepEqual(calls,[]);
  app.S.fatal=null;
  context.location={search:''};
  await app.openInitialFeature();
  assert.deepEqual(calls,[]);
  context.location={search:'?page=owner'};
  await app.openInitialFeature();
  assert.deepEqual(calls,[]);
  context.location={search:'?poll=12'};
  await app.openInitialFeature();
  assert.deepEqual(calls,[]);
  context.location={search:''};
  await app.openInitialFeature();
  assert.deepEqual(calls,[]);
});
const schedule = (date) => ({
  date,
  day: "П’ятниця",
  week_type: "denominator",
  lessons: [],
  slots: [
    ["08:30", "09:50"],
    ["10:00", "11:20"],
    ["11:50", "13:10"],
    ["13:20", "14:40"],
    ["14:50", "16:10"],
  ].map(([startTime, endTime], i) => ({
    number: i + 1,
    startTime,
    endTime,
    lessons: [],
  })),
});
const deferred = () => {
  let resolve;
  const promise = new Promise((r) => (resolve = r));
  return { promise, resolve };
};

test("successful retry leaves the fatal screen after access is restored", async () => {
  const { app, context } = setup();
  context.fetch = async () => result({ error: "Тимчасовий бан" }, 403);
  await app.loadSchedule();
  assert.equal(app.S.fatal, "Тимчасовий бан");
  context.fetch = async () => result(schedule("2026-10-30"));
  await app.loadSchedule();
  assert.equal(app.S.fatal, null);
});

test("transient schedule failure preserves period buttons and navigation", async () => {
  const { app, context, root } = setup();
  context.fetch = async () => result({ error: "Тимчасова помилка" }, 500);
  await app.loadSchedule("2026-10-31");
  assert.equal(app.S.scheduleDate, "2026-10-31");
  assert.ok(!app.S.fatal);
  for (const text of ["Сьогодні", "Завтра", "Профіль", "Спробувати знову"])
    assert.ok(root.textContent.includes(text));
  assert.ok(!root.textContent.includes("Занять немає."));
});

test('schedule shows three periods without manual date controls', async () => {
  const {app,context,root}=setup();
  context.fetch=async()=>result(schedule('2026-10-30'));
  await app.loadSchedule('2026-10-30');
  assert.ok(!allNodes(root).some(node=>node.attrs.type==='date'||node.attrs['aria-label']==='Дні тижня'));
  assert.ok(!allNodes(root).some(node=>node.attrs['aria-label']==='Наступний день'));
  const periods=allNodes(root).find(node=>node.className==='segments');
  assert.deepEqual(allNodes(periods).filter(node=>node.tag==='button').map(node=>node.textContent),['Сьогодні','Завтра','Тиждень']);
});

test("latest selected date wins and the initial request shows loading", async () => {
  const { app, context, root } = setup();
  const first = deferred(),
    second = deferred();
  let requests = 0;
  context.fetch = () => (++requests === 1 ? first.promise : second.promise);
  const oldRequest = app.loadSchedule("2026-10-30");
  assert.ok(!root.textContent.includes("На обрану дату занять немає."));
  assert.equal(app.S.scheduleLoading, true);
  const newRequest = app.loadSchedule("2026-10-31");
  second.resolve(result(schedule("2026-10-31")));
  await newRequest;
  first.resolve(result(schedule("2026-10-30")));
  await oldRequest;
  assert.equal(app.S.schedule.date, "2026-10-31");
  assert.equal(app.S.loading, false);
});

test("a stale weekly failure cannot overwrite a newer day", async () => {
  const { app, context } = setup();
  const week = deferred();
  context.fetch = () => week.promise;
  const pending = app.loadWeek("2026-10-30");
  context.fetch = async () => result(schedule("2026-11-02"));
  await app.loadSchedule("2026-11-02");
  week.resolve(result({error: "obsolete request"}, 503));
  await pending;
  assert.equal(app.S.scheduleView, "day");
  assert.equal(app.S.schedule.date, "2026-11-02");
  assert.equal(app.S.scheduleError, null);
  assert.equal(app.S.loading, false);
});

test("admin queue list does not invent a personal position", () => {
  const { app } = setup();
  app.S.mode = "admin";
  app.S.data.queues = [
    {
      id: 1,
      subject: "Предмет",
      teacher: "Викладач",
      status: "open",
      type: "labs",
      count: 2,
      my_position: null,
    },
  ];
  function nodes(node) {
    return node instanceof Element
      ? [node, ...node.children.flatMap(nodes)]
      : [];
  }
  assert.equal(
    nodes(app.adminPage()).filter((node) => node.className === "position-tile")
      .length,
    0,
  );
});

test("leaving a pending schedule ignores its later failure", async () => {
  const { app, context } = setup();
  const request = deferred();
  context.fetch = (url) =>
    url.includes("/bootstrap")
      ? Promise.resolve(result(app.S.data))
      : request.promise;
  const pending = app.loadSchedule();
  app.navigate("profile");
  await new Promise((resolve) => setImmediate(resolve));
  request.resolve(result({ error: "Old forbidden response" }, 403));
  await pending;
  assert.equal(app.S.tab, "profile");
  assert.equal(app.S.loading, false);
  assert.equal(app.S.scheduleLoading, false);
  assert.ok(!app.S.fatal);
});

test('exam shows start time without a pair number', async () => {
  const {app, context, root} = setup();
  const slot = {number: 566, startTime: '09:15', endTime: '', exam_time: '09:15',
    lessons: [{subject: 'ТЕХ екзамен', teacher: 'Уявний', room: '243а', is_replacement: true}]};
  app.S.data.next_lesson = {...slot, date: app.S.data.today};
  app.S.data.today_slots = [slot];
  context.fetch = async () => result({...schedule(app.S.data.today), slots: [slot]});
  await app.loadSchedule(app.S.data.today);
  for (const text of [root.textContent, app.homePage().textContent]) {
    assert.match(text, /09:15/);
    assert.match(text, /ТЕХ екзамен/);
    assert.doesNotMatch(text, /566|09:15–|Найближча пара/i);
  }
  assert.match(root.textContent, /Уявний/);
  assert.match(root.textContent, /243а/);
});

function weekResponse(url) {
  const params = new URL(url, "https://offline.test").searchParams;
  const monday = new Date(params.get("date") + "T12:00:00Z");
  monday.setUTCDate(monday.getUTCDate() - ((monday.getUTCDay() + 6) % 7));
  return result(Array.from({length: 7}, (_, i) => {
    const day = new Date(monday);
    day.setUTCDate(day.getUTCDate() + i);
    return schedule(day.toISOString().slice(0, 10));
  }));
}

test("week schedule uses one request and five timed slots per day", async () => {
  const { app, context, root } = setup();
  const requested = [];
  context.fetch = async (url) => {
    requested.push(url);
    return weekResponse(url);
  };
  await app.loadWeek("2026-10-30");
  assert.equal(requested.length, 1);
  assert.match(requested[0], /view=week&date=2026-10-30/);
  assert.equal(app.S.weekSchedule[0].date, "2026-10-26");
  assert.equal(app.S.weekSchedule[6].date, "2026-11-01");
  assert.equal(app.S.scheduleView, "week");
  assert.equal(app.S.weekSchedule.length, 7);
  const nodes = (node) =>
    node instanceof Element ? [node, ...node.children.flatMap(nodes)] : [];
  assert.equal(
    nodes(root).filter(
      (node) => node.tag === "article" && node.className.includes("lesson"),
    ).length,
    35,
  );
  assert.equal(root.textContent.split("14:50–16:10").length - 1, 7);
});

test('retrying a failed weekly schedule keeps the week view', async () => {
  const {app,context,root}=setup();
  context.fetch=async()=>result({error:'Тимчасова помилка'},500);
  await app.loadWeek('2026-10-30');
  const retry=allNodes(root).find(node=>node.tag==='button'&&node.textContent==='Спробувати знову');
  context.fetch=async url=>weekResponse(url);
  await retry.listeners.click();
  assert.equal(app.S.scheduleView,'week');
  assert.equal(app.S.weekSchedule.length,7);
});

test('compact schedule shows subgroup details and marks an active lesson only on its own date', () => {
  const {app}=setup(true);
  app.S.data.next_lesson={date:'2026-10-30',number:2,ongoing:true};
  const slot={number:2,startTime:'10:00',endTime:'11:20',lessons:[
    {subject:'Мережі',teachers_raw:[{name:'Викладач 1',room:'A1'},{name:'Викладач 2',room:'A2'}],is_replacement:true},
    {subject:'Скасовано',note:'Підгрупа 2'},
  ]};
  const today=app.design.lessonCard(slot,'2026-10-30').textContent;
  for(const text of ['10:00–11:20','Мережі','ауд. A1','ауд. A2','Заміна','Скасовано','Підгрупа 2','Триває'])assert.ok(today.includes(text),text);
  assert.doesNotMatch(app.design.lessonCard(slot,'2026-10-29').textContent,/Триває/);
});

test("day timetable renders five numbered timed slots without inventing lessons", async () => {
  const { app, context, root } = setup();
  context.fetch = async () =>
    result({
      ...schedule("2026-11-03"),
      lessons: [{ number: 2, subject: "Тестовий модуль Гама" }],
      slots: [
        ["08:30", "09:50"],
        ["10:00", "11:20"],
        ["11:50", "13:10"],
        ["13:20", "14:40"],
        ["14:50", "16:10"],
      ].map((times, i) => ({
        number: i + 1,
        startTime: times[0],
        endTime: times[1],
        lessons:
          i === 1
            ? [
                {
                  number: 2,
                  subject: "Тестовий модуль Гама",
                  teachers_raw: [{ name: "Викладач", room: "231" }],
                },
              ]
            : [],
      })),
    });
  await app.loadSchedule("2026-11-03");
  const nodes = (node) =>
    node instanceof Element ? [node, ...node.children.flatMap(nodes)] : [];
  const slots = nodes(root).filter(
    (n) => n.tag === "article" && n.className.includes("lesson"),
  );
  assert.equal(slots.length, 5);
  assert.ok(slots[4].textContent.includes("5"));
  assert.ok(slots[4].textContent.includes("14:50–16:10"));
  assert.ok(slots[4].textContent.includes("Заняття немає"));
  assert.ok(!slots[4].textContent.includes("Тестовий модуль Гама"));
  assert.ok(slots[1].textContent.includes("Тестовий модуль Гама"));
  assert.ok(slots[1].textContent.includes("Викладач · ауд. 231"));
});

test("Telegram avatars keep initials on missing photo and never rerender an active form", async () => {
  const { app, context, root } = setup();
  app.S.data.me.is_registered = true;
  context.URL = {
    createObjectURL: () => "blob:own-telegram-photo",
    revokeObjectURL() {},
  };
  context.document.querySelectorAll = () => [];
  const requests = [];
  context.fetch = async (path, options) => {
    requests.push([path, options]);
    return path.includes("/bot")
      ? { status: 204 }
      : { status: 200, blob: async () => ({ type: "image/jpeg" }) };
  };
  const originalForm = root.children;
  await app.loadAvatars();
  assert.equal(root.children, originalForm);
  assert.equal(app.S.avatars.me, "blob:own-telegram-photo");
  const nodes = (node) =>
    node instanceof Element ? [node, ...node.children.flatMap(nodes)] : [];
  assert.equal(
    nodes(app.topbar()).filter(
      (node) =>
        node.tag === "img" && node.attrs.src === "blob:own-telegram-photo",
    ).length,
    1,
  );
  assert.equal(
    nodes(app.profilePage()).filter((node) => node.tag === "img").length,
    1,
  );
  assert.ok(app.topbar().textContent.includes("ПІ"));
  assert.equal(requests.length, 1);
  assert.ok(
    requests.every(
      ([, opts]) => opts.headers.Authorization === "tma signed-test-data",
    ),
  );
  await app.loadAvatars();
  assert.equal(requests.length, 1);
});

test("an archived Saturday stays dated history and never carries into the next week", async () => {
  const { app, context, root } = setup();
  context.fetch = async (url) => {
    const date = new URL(url, "https://offline.test").searchParams.get("date");
    return result({
      ...schedule(date),
      source_day: date === "2026-10-31" ? "Понеділок" : null,
      working_day_archived: date === "2026-10-31",
    });
  };
  await app.loadSchedule("2026-10-31");
  assert.match(root.textContent, /Завершено/);
  context.fetch = async url => weekResponse(url);
  await app.loadWeek("2026-11-03");
  assert.doesNotMatch(root.textContent, /За розкладом:|Завершено/);
});

test("Active Mini App styles support reduced motion and transparency", () => {
  const dir = path.join(__dirname, "../queue_bot/mini_app/static");
  const html = fs.readFileSync(path.join(dir, "index.html"), "utf8");
  const css = Array.from(html.matchAll(/href="\/app\/([^"]+\.css)"/g),
    ([, file]) => fs.readFileSync(path.join(dir, file), "utf8")).join("\n");
  assert.match(css, /prefers-reduced-motion/);
  assert.match(css, /prefers-reduced-transparency/);
});

test("All files cached during service worker installation exist", async () => {
  const dir = path.join(__dirname, "../queue_bot/mini_app/static");
  const worker = fs.readFileSync(path.join(dir, "sw.js"), "utf8");
  const listeners = {};
  let pending;
  const cache = {
    addAll(urls) {
      assert.ok(urls.includes("/app/"));
      for (const url of urls) {
        const file = url === "/app/" ? "index.html" : url.slice("/app/".length);
        assert.ok(fs.statSync(path.join(dir, file)).isFile(), url);
      }
    },
  };
  vm.runInNewContext(worker, {
    self: { addEventListener(name, handler) { listeners[name] = handler; } },
    caches: { open: async () => cache },
  });
  listeners.install({ waitUntil(value) { pending = value; } });
  assert.ok(pending);
  await pending;
});

test("Liquid Optics exposes one reusable lens controller for navigation and segments", () => {
  const { app } = setup();
  assert.equal(typeof app.attachLiquidLens, "function");
});

test("Liquid Optics exposes press handling separately from queue business actions", () => {
  const { app } = setup();
  assert.equal(typeof app.installPressOptics, "function");
});

test("Liquid lens prevents a synthetic click from navigating twice after pointer release", () => {
  const source = fs.readFileSync(
    path.join(__dirname, "../queue_bot/mini_app/static/optics.js"),
    "utf8",
  );
  assert.match(source, /suppressClickUntil/);
  assert.match(source, /activate/);
});

const allNodes = node => node instanceof Element ? [node,...node.children.flatMap(allNodes)] : [];

test('bottom navigation exposes the main destinations for each role', () => {
  const opened = [];
  const {app} = setup(true, {open: key => opened.push(key)});
  const tabs = () => app.design.navigation().querySelector('.bottom-nav').querySelectorAll('[data-page]');
  assert.deepEqual(Array.from(tabs(), node => node.dataset.page), ['home', 'queues', 'journal', 'profile']);
  tabs().find(node => node.dataset.page === 'journal').listeners.click();
  assert.deepEqual(opened, ['journal']);

  app.S.mode = 'admin';
  app.S.queue = {id: 1};
  assert.deepEqual(Array.from(tabs(), node => node.dataset.page), ['home', 'admin', 'journal', 'profile']);
  assert.equal(tabs().filter(node => node.attrs['aria-current'] === 'page').length, 1);
  assert.equal(tabs().find(node => node.attrs['aria-current'] === 'page').dataset.page, 'admin');
});

test('the admin landing page puts direct access to active queues first', () => {
  const {app} = setup(true);
  app.S.mode = 'admin';
  app.S.data.queues = [{id: 1, subject: 'Тестовий модуль Гама', teacher: 'Викладач', status: 'open', count: 2}];
  const page = app.adminPage();
  assert.match(page.textContent, /Створити/);
  assert.match(page.textContent, /Тестовий модуль Гама/);
  assert.doesNotMatch(page.textContent, /Поточні дані|Швидкі дії/);
});

test('coordinator sees only the state changes that are possible now',()=>{
  const {app}=setup();
  app.S.data.me.is_admin=true;
  app.S.queue={id:1,subject:'ТЕХ',teacher:'Викладач',status:'open',count:0,labs:[],entries:[]};
  const buttons=()=>allNodes(app.queuePage()).filter(n=>n.tag==='button').map(n=>n.textContent);
  assert.ok(!buttons().includes('Призупинити'),'студент не бачить керування');
  app.S.mode='admin';
  for(const label of ['Призупинити','Закрити запис','Опис і ліміт','В архів'])assert.ok(buttons().includes(label),label);
  assert.ok(!buttons().includes('Відновити'));
  app.S.queue.status='paused';
  assert.ok(buttons().includes('Відновити')&&buttons().includes('Закрити запис')&&!buttons().includes('Призупинити'));
  app.S.queue.status='closed';
  assert.ok(buttons().includes('Відкрити запис')&&buttons().includes('Призупинити')&&!buttons().includes('Закрити запис'));
  app.S.queue.status='archived';
  assert.ok(!buttons().includes('Відкрити запис')&&!buttons().includes('В архів'));
});

test('paused queue explains itself and hides answers that the server would reject',()=>{
  const {app}=setup();
  app.S.queue={id:1,subject:'ТЕХ',status:'paused',description:'Ауд. 231',capacity:20,count:1,labs:[],
    entries:[{id:1,name:'Тест Студент',position:1,is_me:true}],
    lesson:{id:1,ends_at:1800000000,own:{state:'called',token:'t'},states:{'1':'Викликано'}}};
  const text=app.queuePage().textContent;
  for(const value of ['Призупинено','Місця збережено','Ауд. 231','Зайнято 1 з 20'])assert.ok(text.includes(value),value);
  assert.doesNotMatch(text,/Готовий здавати|Запізнююсь/);
});

test('lost connection keeps the last data on screen and marks it as stale',async()=>{
  const {app,context,root}=setup();
  app.S.data.me.is_registered=true;app.S.tab='home';
  context.fetch=async()=>{throw new TypeError('Failed to fetch');};
  await app.load();
  assert.ok(!app.S.fatal);
  assert.match(root.textContent,/Немає з’єднання/);
  assert.match(root.textContent,/Тест Студент/);
  context.fetch=async()=>result(app.S.data);
  await app.load();
  assert.doesNotMatch(root.textContent,/Немає з’єднання/);
});

test('home and labs page show the progress counted by the server',()=>{
  const {app}=setup();
  app.S.data.labs={period:'2026:1',done:1,total:3,subjects:[{key:'a',name:'Предмет А',done:1,total:3,works:[
    {number:1,title:'ЛР 1',grades:[5],status:'graded',status_label:'Оцінено'},
    {number:2,title:'ЛР 2',grades:[4],status:'partial',status_label:'Частково оцінено'},
    {number:3,title:'ЛР 3',grades:[],status:'missing',status_label:'Не здано'}]}]};
  assert.match(app.homePage().textContent,/Здано 1 з 3/);
  const page=app.design.labsPage();
  allNodes(page).find(n=>n.attrs['aria-expanded']==='false').listeners.click();
  assert.match(app.design.labsPage().textContent,/ЛР 3\s+Не здано/);
});

test('admin menus do not expose removed statistics or reports', () => {
  const {app}=setup();
  app.S.mode='admin';
  app.S.data.me.is_admin=true;
  app.S.data.me.is_owner=true;
  const page=app.adminPage();
  assert.doesNotMatch(page.textContent,/Звіти|Статистика|діаграми/);
});
test('home shows one place card, the upcoming class and other records', () => {
  const {app}=setup();
  app.S.data.next_lesson={date:'2026-10-30',startTime:'11:50',endTime:'13:10',lessons:[{subject:'Тестовий модуль Гама',room:'231'}]};
  app.S.data.queues=[{id:1,subject:'Тестовий модуль Гама',status:'open',my_position:8,my_labs:[4],my_planned_minutes:30,wait:{people_ahead:3}},
    {id:2,subject:'Тестовий модуль Бета',status:'closed',my_position:15,my_labs:[3],my_planned_minutes:10}];
  const page=app.homePage(), text=page.textContent;
  for(const value of ['Ваше місце','№ 8','Перед вами: 3','Найближча пара','11:50','Ауд. 231','Інші записи','Місце №15','Запис закрито']) assert.ok(text.includes(value),value);
  assert.equal(text.split('Тестовий модуль Гама').length-1,2, 'запис показано один раз, а другий збіг — назва пари');
  assert.ok(!text.includes('Черги на здачу'));
  app.S.data.queues=[];
  assert.ok(app.homePage().textContent.includes('Ви ще не записані в жодну чергу'));
});
test('queue detail offers eligible students one join action before participants', () => {
  const {app}=setup();
  const q={id:1,subject:'Предмет',teacher:'Викладач',status:'open',count:1,labs:[],entries:[{id:2,name:'Інший студент',position:1}],wait:{minutes:null,people_ahead:1,live:false}};
  app.S.queue=q;
  const label='Стати в чергу';
  const page=app.queuePage();
  const text=page.textContent;
  assert.equal(allNodes(page).filter(n=>n.tag==='button'&&n.textContent.includes(label)).length,1);
  assert.ok(text.indexOf(label)<text.indexOf('Учасники'));
  assert.match(text,/Час невідомий.*Попереду: 1/);
  q.status='closed';
  assert.doesNotMatch(app.queuePage().textContent,/Стати в чергу/);
  q.status='open';
  app.S.mode='admin';
  app.S.data.me.is_admin=true;
  assert.doesNotMatch(app.queuePage().textContent,/Стати в чергу/);
});

test('signup offers numbered buttons through 100 without a position field', () => {
  const {app,context}=setup(true);
  const body=new Element('body');
  context.document.body=body;
  context.requestAnimationFrame=()=>{};
  app.design.joinWizard({id:1,subject:'Предмет',status:'open',labs:[],entries:[{position:22,vacant:false}],append_position:23});
  const nodes=()=>allNodes(body);
  const find=label=>nodes().find(n=>n.attrs['aria-label']===label);
  assert.ok(!nodes().some(n=>n.tag==='input'));
  assert.equal(nodes().filter(n=>n.attrs['data-position']!==undefined).length,10);
  assert.equal(nodes().find(n=>n.tag==='button'&&n.textContent.includes('Підтвердити запис'))?.disabled,true);
  assert.equal(find('Попередні місця').attrs.disabled,'');
  find('Наступні місця').listeners.click();
  find('Наступні місця').listeners.click();
  assert.equal(find('Місце 22, зайняте').attrs.disabled,'');
  find('Місце 21, вільне').listeners.click();
  assert.equal(find('Місце 21, вільне').attrs['aria-pressed'],'true');
  assert.equal(nodes().find(n=>n.tag==='button'&&n.textContent.includes('Зайняти місце №21'))?.disabled,false);
  assert.doesNotMatch(body.textContent,/Перевір деталі запису|Продовжити/);
  for(let page=2;page<9;page++)find('Наступні місця').listeners.click();
  assert.equal(find('Наступні місця').attrs.disabled,'');
  assert.ok(find('Місце 100, вільне'));
});

test('join refresh clears a taken place and handles a changed lab catalog', async () => {
  const {app,context}=setup(true);
  const body=new Element('body');
  context.document.body=body;
  context.requestAnimationFrame=()=>{};
  const queue={id:1,subject:'Предмет',status:'open',labs:[],entries:[],append_position:1};
  app.design.joinWizard(queue);
  const click=label=>allNodes(body).find(n=>n.attrs['aria-label']===label).listeners.click();
  click('Місце 1, вільне');
  const pending=deferred();
  context.fetch=()=>pending.promise;
  const refresh=click('Оновити місця');
  assert.ok(allNodes(body).find(n=>n.tag==='button'&&n.textContent.includes('Зайняти місце №1')).disabled);
  pending.resolve(result({...queue,join_slots:[{number:1,state:'busy'}]}));
  await refresh;
  assert.match(body.textContent,/Обране місце вже зайняте/);
  assert.doesNotMatch(body.textContent,/Зайняти місце №1/);
  context.fetch=async()=>result({...queue,labs:[{number:3,max_minutes:15}]});
  await click('Оновити місця');
  assert.match(body.textContent,/Лабораторна №3/);
  assert.match(body.textContent,/Перелік робіт змінився/);
});

test('queue detail shows record actions right under the place, before participants', () => {
  const {app}=setup();
  app.S.queue={id:1,subject:'Тестовий модуль Гама',teacher:'Викладач',status:'open',count:1,labs:[{number:4}],entries:[{id:1,name:'Тест Студент',position:8,is_me:true,labs:[4],planned_minutes:30}]};
  const page=app.queuePage(), text=page.textContent;
  assert.ok(text.indexOf('Ваше місце')<text.indexOf('Дії із записом'));
  assert.ok(text.indexOf('Дії із записом')<text.indexOf('Учасники'));
  for(const value of ['Позначити здані роботи','Завершити підхід','Роботи і час','Хочу вище','Хочу нижче','Вийти з черги','Запропонувати обмін']) assert.ok(text.includes(value),value);
  assert.equal(allNodes(page).filter(n=>n.tag==='details').length,0);
  assert.equal(allNodes(page).filter(n=>n.className==='queue-dock').length,1);
});

test('login errors distinguish credentials, browser context and nonce while ignoring untrusted query text',()=>{
  const {app}=setup();
  assert.match(app.loginFailureMessage('client_config'),/Client ID і Client Secret/);
  assert.match(app.loginFailureMessage('browser_changed'),/те саме вікно/);
  assert.match(app.loginFailureMessage('nonce_missing'),/Код для підтримки: nonce_missing/);
  assert.equal(app.loginFailureMessage('PRIVATE_TOKEN<script>'),'Вхід не завершено. Спробуйте ще раз.');
});

test('a custom upcoming date does not select Today or show a false lens',async()=>{
  const {app,context,root}=setup();
  context.fetch=async()=>result(schedule('2026-11-02'));
  await app.loadSchedule('2026-11-02');
  const segments=allNodes(root).find(n=>n.className==='segments');
  assert.ok(segments);
  assert.equal(allNodes(segments).filter(n=>n.tag==='button'&&n.className==='selected').length,0);
  assert.equal(allNodes(segments).find(n=>n.className==='liquid-lens').hidden,true);
});
test('secondary queue actions are visible without expanding anything',()=>{
  const {app}=setup();
  app.S.queue={id:1,subject:'Предмет',teacher:'Викладач',status:'open',count:1,labs:[{number:1}],entries:[{id:1,name:'Тест Студент',position:1,is_me:true,labs:[1]}]};
  const page=app.queuePage();
  const actions=allNodes(page).find(n=>String(n.className||'').split(' ').includes('queue-actions'));
  assert.ok(actions);
  for(const value of ['Роботи і час','Запропонувати обмін','Вийти з черги']) assert.ok(actions.textContent.includes(value),value);
  assert.ok(!page.textContent.includes('Не здав — у кінець'));
});

test('active lesson exposes readiness and actual completion even before a serving turn',()=>{
  const {app}=setup();
  app.S.queue={id:1,subject:'ТЕХ',status:'open',count:1,labs:[{number:1}],
    entries:[{id:1,name:'Тест Студент',position:5,is_me:true,labs:[1]}],
    lesson:{id:1,ends_at:1800000000,people_ahead:0,current_name:'Тест Студент',
      own:{state:'called',token:'test'},states:{'1':'Викликано'}}};
  const page=app.queuePage();
  const buttons=allNodes(page).filter(n=>n.tag==='button');
  assert.ok(page.textContent.includes('10 хвилин'));
  assert.ok(buttons.some(n=>n.textContent.includes('Готовий здавати')));
  assert.ok(buttons.some(n=>n.textContent.includes('Не готовий, пропустити мене')));
  assert.ok(!buttons.some(n=>n.textContent.includes('Не здав — у кінець')));
  assert.ok(buttons.some(n=>n.textContent.includes('Завершити підхід')));
  assert.ok(buttons.some(n=>n.textContent.includes('Позначити здані роботи')));
  app.S.queue.lesson.own.state='serving';
  const serving=app.queuePage();
  assert.ok(serving.textContent.includes('Завершити підхід'));
});

test('late student can confirm arrival without losing their queue position',()=>{
  const {app}=setup();
  app.S.queue={id:1,subject:'ТЕХ',status:'open',count:1,labs:[{number:1}],
    entries:[{id:1,name:'Тест Студент',position:2,is_me:true,labs:[1]}],
    lesson:{id:1,ends_at:1800000000,people_ahead:null,own:{state:'late',token:'test'},states:{'1':'Запізнюється'}}};
  const page=app.queuePage();
  assert.ok(page.textContent.includes('Запізнюється'));
  assert.ok(page.textContent.includes('Я вже на місці'));
  assert.ok(page.textContent.includes('На цій парі не буду'));
  assert.equal(app.S.queue.entries[0].position,2);
});

test('live queue groups present students before not-ready and late students with saved numbers',()=>{
  const {app}=setup();
  app.S.queue={id:1,subject:'ТЕХ',status:'open',count:3,labs:[{number:1}],
    entries:[{id:2,name:'Присутній Студент',position:2,labs:[1]},
      {id:1,name:'Неготовий Студент',position:1,is_me:true,labs:[1]},
      {id:3,name:'Запізнілий Студент',position:3,labs:[1]}],
    lesson:{id:1,ends_at:1800000000,people_ahead:null,current_name:'Присутній Студент',
      ready_ids:[2],deferred_ids:[1,3],own:{state:'not_ready',token:'test'},
      states:{'2':'Викликано · підтверджує готовність','1':'Не готовий · тимчасово пропускаємо',
        '3':'Запізнюється · очікуємо о 08:55'}}};
  const page=app.queuePage();
  const list=allNodes(page).find(n=>(n.className||'').split(' ').includes('entry-list'));
  assert.ok(list.textContent.indexOf('На місці — порядок виклику') < list.textContent.indexOf('Присутній Студент'));
  assert.ok(list.textContent.indexOf('Присутній Студент') < list.textContent.indexOf('Поки пропускаємо'));
  assert.ok(list.textContent.indexOf('Поки пропускаємо') < list.textContent.indexOf('Неготовий Студент'));
  assert.ok(list.textContent.includes('Запізнюється · очікуємо о 08:55'));
  assert.ok(page.textContent.includes('Вже готовий, повернути до виклику'));
  assert.ok(!page.textContent.includes('Твоя черга'));
  assert.deepEqual(app.S.queue.entries.map(e=>e.position),[2,1,3]);
  app.S.queue.lesson.own.state='present';
  assert.ok(app.queuePage().textContent.includes('Поки не готовий, пропустити мене'));
});

test('serving student sees their reminder and a separate response deadline in Kyiv time',()=>{
  const {app}=setup();
  app.S.queue={id:1,subject:'ТЕХ',status:'open',count:1,labs:[{number:1}],
    entries:[{id:1,name:'Тест Студент',position:1,is_me:true,labs:[1],planned_minutes:20}],
    lesson:{id:1,ends_at:1800000000,people_ahead:0,own:{state:'serving',token:'test',turn_due:Date.parse('2026-11-03T07:00:00Z')/1000},states:{'1':'Зараз здає'}}};
  let page=app.queuePage();
  assert.ok(page.textContent.includes('Нагадування про завершення о 09:00'));
  assert.ok(page.textContent.includes('Ще здаю'));
  assert.ok(page.textContent.includes('Завершити підхід'));
  app.S.queue.lesson.own.turn_due=0;
  app.S.queue.lesson.own.deadline=Date.parse('2026-11-03T07:10:00Z')/1000;
  page=app.queuePage();
  assert.ok(page.textContent.includes('продовжіть час до 09:10'));
});




test('student queues show personal places first and retain search while changing type', () => {
  const {app} = setup(true);
  app.S.data.queues = [
    {id: 1, subject: 'ТЕХ', teacher: 'Тестовий', type: 'consultation', status: 'open', count: 3},
    {id: 2, subject: 'ТЕХ', teacher: 'Тестовий', type: 'lesson', status: 'open', count: 5, my_position: 2},
    {id: 3, subject: 'ТБМ', teacher: 'Умовний', type: 'lesson', status: 'open', count: 2},
  ];
  const page = app.queuesPage();
  assert.ok(page.textContent.indexOf('Мої записи') < page.textContent.indexOf('Доступні черги'));
  assert.match(page.textContent, /Місце №2/);
  const search = page.querySelector('input');
  search.value = 'тЕх';
  search.listeners.input();
  assert.equal(page.querySelectorAll('.queue-row').length, 2);
  const type = page.querySelector('select');
  type.value = 'consultation';
  type.listeners.change();
  assert.equal(search.value, 'тЕх');
  assert.equal(page.querySelectorAll('.queue-row').length, 1);
  assert.match(page.querySelector('.queue-row').textContent, /Консультація/);
});

test('profile holds learning, appearance and support; queues hold the records', () => {
  const {app} = setup(true);
  app.S.data.queues = [{id: 1, subject: 'ТЕХ', status: 'open', my_position: 2}];
  const tabs = allNodes(app.bottomnav()).filter(n => n.tag === 'button');
  assert.equal(tabs.some(n => n.attrs['data-page'] === 'more'), false);
  assert.equal(tabs.find(n => n.attrs['data-page'] === 'profile')?.textContent.trim(), 'Профіль');
  const profile = app.profilePage();
  assert.match(profile.textContent, /Навчання/);
  assert.match(profile.textContent, /Підтримка/);
  assert.match(profile.textContent, /Оформлення/);
  assert.doesNotMatch(profile.textContent, /Мої записи|Встановити PWA/);
  assert.match(app.queuesPage().textContent, /Мої записи/);
});

test('admin mode switch lives only in the profile; the top bar stays the same',()=>{
  const {app}=setup(true,{open(){}});
  app.S.mode='student';app.S.data.me.is_admin=true;
  const top=app.design.topbar();
  assert.ok(!allNodes(top).some(n=>/Режим адміністратора|До адміна|Оформлення/.test(n.attrs['aria-label']||'')));
  assert.ok(allNodes(app.design.profilePage()).some(n=>n.tag==='button'&&n.textContent.includes('Режим адміністратора')));
  assert.ok(top.textContent.includes('ПІ-231'));
  app.S.data.me.is_admin=false;
  assert.ok(!allNodes(app.design.profilePage()).some(n=>n.tag==='button'&&n.textContent.includes('Режим адміністратора')));
});

test('bootstrap selects admin mode once and preserves deliberate student mode',async()=>{
  const {app,context}=setup(false,{open(){}});
  app.setRender(()=>{});app.S.tab='home';app.S.modeInitialized=false;
  context.fetch=async url=>result(String(url).includes('/admin/users')?{users:[]}:{me:{name:'Власник',is_admin:true,is_registered:true},queues:[],swaps:[],today:'2026-11-06'});
  await app.load();assert.equal(app.S.mode,'admin');assert.equal(app.S.tab,'home');
  app.S.mode='student';app.S.tab='queues';
  await app.load();assert.equal(app.S.mode,'student');
});

test('admin journal tab requests full group scope',()=>{
  const calls=[];const {app}=setup(true,{open:(...args)=>calls.push(args)});
  app.S.mode='admin';app.S.data.me.is_admin=true;
  app.bottomnav().querySelectorAll('[data-page]').find(n=>n.dataset.page==='journal').listeners.click();
  assert.equal(calls[0][0],'journal');assert.match(calls[0][2],/scope=group/);
});

test('group management is offered only in admin mode',()=>{
  const {app}=setup();
  assert.doesNotMatch(app.homePage().textContent,/Керування групою/);
  app.S.mode='admin';
  assert.match(app.homePage().textContent,/Керування групою/);
  assert.doesNotMatch(app.homePage().textContent,/Налаштування власника/);
  app.S.data.me.is_owner=true;
  assert.match(app.homePage().textContent,/Налаштування власника/);
});

test('remaining subject pairs appear in queue lists and details', () => {
  const {app} = setup();
  const queue = {id:1,subject:'ТЕХ',teacher:'Тестовий',type:'lesson',status:'open',count:0,my_position:null,labs:[],entries:[],
    pair_plan:{remaining:2,finish_date:'2026-12-03'}};
  app.S.data.queues = [queue];
  app.S.queue = queue;
  const detail = /Залишилось пар: 2 · остання пара 03\.12\.2026/;
  assert.match(app.queuesPage().textContent, detail);
  assert.match(app.queuePage().textContent, detail);
  queue.pair_plan = null;
  assert.doesNotMatch(app.queuePage().textContent, /Залишилось пар/);
});

test('consultation queues display selected labs and planned time', () => {
  const {app} = setup();
  app.S.queue = {id:1,subject:'ТЕХ',teacher:'Тестовий',type:'consultation',status:'open',count:1,my_position:1,
    labs:[{number:1,max_minutes:40}],entries:[{id:1,name:'Студент',is_me:true,position:1,labs:[1],planned_minutes:30}]};
  const text = app.queuePage().textContent;
  assert.match(text, /№1/);
  assert.match(text, /30 хв/);
  assert.match(text, /Позначити здані роботи/);
  assert.match(text, /Роботи і час/);
});

test('refreshing a queue deleted elsewhere returns to the up-to-date list', async () => {
  const {app, context} = setup(true);
  app.setRender(() => {});
  app.S.tab = 'admin';
  app.S.mode = 'admin';
  app.S.modeInitialized = true;
  app.S.queue = {id: 14, subject: 'Видалена черга', status: 'open'};
  const requested = [];
  context.fetch = async url => {
    requested.push(url);
    if (url.includes('/bootstrap')) {
      return result({...app.S.data, queues: [{id: 15}]});
    }
    return result({error: 'Ця черга вже завершена або недоступна.'}, 400);
  };
  await app.load();
  assert.equal(app.S.queue, null);
  assert.equal(app.S.fatal, null);
  assert.equal(app.S.data.queues[0].id, 15);
  assert.ok(requested.every(url => !url.includes('/queues/14')));
});
