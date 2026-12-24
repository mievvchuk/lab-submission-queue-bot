const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");

class Element {
  constructor(tag, attrs = {}, children = []) {
    this.tag = tag;
    this.attrs = attrs;
    this.children = children;
    this.events = {};
    this.value = attrs.value ?? "";
    this.classList = { add() {}, toggle() {} };
    this.checked = Boolean(attrs.checked);
    this.disabled = Boolean(attrs.disabled);
    this.isConnected = true;
    this.hidden = Boolean(attrs.hidden);
    for (const [key, value] of Object.entries(attrs))
      if (key.startsWith("on")) this.events[key.slice(2)] = value;
  }
  append(...nodes) {
    // Native Element.append stringifies non-node values, including null.
    this.children.push(
      ...nodes.map((n) => (n instanceof Element ? n : String(n))),
    );
  }
  replaceChildren(...nodes) {
    this.children = [];
    this.append(...nodes);
  }
  addEventListener(name, handler) {
    this.events[name] = handler;
  }
  setAttribute(key, value) {
    this.attrs[key] = value;
  }
  getAttribute(key) {
    return this.attrs[key];
  }
  reportValidity() {
    return true;
  }
  querySelectorAll(selectors) {
    return descendants(this).filter(
      (node) => node !== this && selectors.split(",").includes(node.tag),
    );
  }
  get textContent() {
    return this.children
      .map((node) =>
        node instanceof Element ? node.textContent : String(node),
      )
      .join(" ");
  }
  set textContent(value) {
    this.children = [value];
  }
}
function descendants(node) {
  return node instanceof Element
    ? [node, ...node.children.flatMap(descendants)]
    : [];
}
function setup(transport, helpers = {}) {
  const context = vm.createContext({
    window: {},
    URLSearchParams,
    Date,
    FileReader: class {},
  });
  for (const file of ["features.js"])
    vm.runInContext(
      fs.readFileSync(path.join(__dirname, "../queue_bot/mini_app/static", file), "utf8"),
      context,
    );
  const S = {
    epoch: 0,
    busy: false,
    mode: "student",
    data: { me: { is_admin: true, is_owner: true } },
  };
  const el = (tag, attrs = {}, ...children) => {
    const node = new Element(tag, attrs);
    node.append(
      ...children
        .flat(Infinity)
        .filter((n) => n !== null && n !== false && n !== undefined),
    );
    return node;
  };
  const panels = [],
    notices = [];
  let renders = 0;
  const features = context.window.createPI231Features({
    S,
    el,
    btn: (label, fn, cls) => el("button", { onclick: fn, class: cls }, label),
    small: (label) => el("small", {}, label),
    badge: (label) => el("span", {}, label),
    api: transport,
    toast: (...args) => notices.push(args),
    sheet: () => {
      const panel = el("section");
      panels.push(panel);
      return panel;
    },
    closeSheet() {},
    navigate() {},
    render() {
      renders++;
    },
    isAdmin: () => S.mode === "admin" && S.data.me.is_admin,
    ...helpers,
  });
  return { S, features, panels, notices, context, renders: () => renders };
}
const deferred = () => {
  let resolve, reject;
  const promise = new Promise((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { resolve, reject, promise };
};

test('back follows the entry tab and nested feature routes', async () => {
  const targets = [];
  const { S, features } = setup(async () => ({}), {
    navigate: tab => targets.push(tab),
    openQueue: id => targets.push(id),
  });
  for (const tab of ['home', 'schedule', 'profile']) {
    S.tab = tab;
    await features.open('help');
    descendants(features.page('help')).find(n => n.tag === 'button' && n.attrs['aria-label'] === 'Назад').events.click();
    assert.equal(targets.at(-1), tab);
  }
  S.mode = 'admin';
  await features.open('owner');
  await features.open('admin-admins');
  await features.back();
  assert.equal(S.feature, 'owner');
  await features.back();
  assert.equal(targets.at(-1), 'profile');
  await features.open('admin-history', false, '?sid=7');
  await features.back();
  assert.equal(S.feature, 'admin-history');
  await features.back();
  S.queue = { id: 7 };
  await features.open('admin-history', false, '?sid=7');
  await features.back();
  assert.equal(targets.at(-1), 7);
});

test("an old feature response cannot overwrite the newly opened feature", async () => {
  const pending = deferred();
  const { features, S } = setup((path) =>
    path === "/bugs" ? pending.promise : Promise.resolve({ items: [] }),
  );
  const old = features.open("bugs");
  assert.match(features.page("bugs").textContent, /Завантаження/);
  await features.open("proposals");
  pending.reject(Object.assign(new Error("stale error"), { status: 403 }));
  await old;
  assert.doesNotMatch(
    features.page("proposals").textContent,
    /stale error|Завантаження/,
  );
  assert.match(features.page("proposals").textContent, /немає записів/);
  assert.equal(S.fatal, null);
});

test("owner-only features never request data after switching to student mode", async () => {
  let requests = 0;
  const { features } = setup(async () => {
    requests++;
    return {};
  });
  await features.open("owner");
  assert.equal(requests, 0);
  assert.match(features.page("owner").textContent, /Недостатньо прав/);
});

test('administrator names accompany identifiers with a truthful unregistered fallback', async()=>{
  const {S,features}=setup(async()=>({items:[{telegram_id:123,full_name:'Петренко Іван'},{telegram_id:456,full_name:null}]}));
  S.mode='admin';await features.open('admin-admins');const text=features.page('admin-admins').textContent;
  assert.match(text,/Петренко Іван/);assert.match(text,/Telegram ID: 123/);
  assert.match(text,/Профіль ще не зареєстрований/);assert.match(text,/Telegram ID: 456/);
});

test('owner sees administrator roles and cannot revoke own rights', async()=>{
  const {S,features}=setup(async()=>({roles:{headman:'Староста',deputy:'Заступник старости'},items:[
    {telegram_id:1,full_name:'Власник',role:'deputy',title:'Заступник старости, головний адміністратор',is_owner:true},
    {telegram_id:2,full_name:'Адмін',role:null,title:'Адміністратор',is_owner:false}]}));
  S.mode='admin';await features.open('admin-admins');const text=features.page('admin-admins').textContent;
  assert.match(text,/Заступник старости, головний адміністратор/);
  assert.equal(text.split('Зберегти роль').length-1,2);assert.equal(text.split('Зняти права').length-1,1);
});

test("queue creation submits numeric catalog IDs and server errors stay in the form", async () => {
  const requests = [];
  const { features, S } = setup(async (path, body) => {
    requests.push([path, body]);
    if (path === "/catalog")
      return {
        subjects: [
          { id: 12, name: "Предмет", teachers: [{ id: 34, name: "Викладач" }] },
        ],
      };
    throw new Error("Черга вже існує");
  });
  await features.open("create");
  const page = features.page("create"),
    selects = descendants(page).filter((node) => node.tag === "select");
  selects[0].value = "normal";
  selects[1].value = "12";
  selects[1].events.change();
  selects[2].value = "34";
  const form = descendants(page).find((node) => node.tag === "form");
  await form.events.submit({ preventDefault() {} });
  assert.equal(requests[1][1].subject_id, 12);
  assert.equal(requests[1][1].teacher_id, 34);
  assert.match(form.textContent, /Черга вже існує/);
  assert.equal(S.busy, false);
  assert.ok(
    form
      .querySelectorAll("button,input,select,textarea")
      .every((node) => !node.disabled),
  );
});

test("access failures replace protected content with the global fatal state", async () => {
  const error = Object.assign(new Error("Доступ відкликано"), { status: 403 });
  const { features, S, renders } = setup(async () => {
    throw error;
  });
  S.mode = "admin";
  await features.open("admin-history");
  assert.equal(S.fatal, "Доступ відкликано");
  assert.ok(renders() >= 2);
});

test("successful feature retry clears a previous global fatal error", async () => {
  const { features, S } = setup(async () => ({ items: [] }));
  S.fatal = "Доступ був тимчасово обмежений";
  await features.open("proposals");
  assert.equal(S.fatal, null);
});

test("a successful mutation refresh releases the global busy controls", async () => {
  const busy = [],
    { features, S } = setup(
      async (path, body) => (body ? { message: "Надіслано" } : { items: [] }),
      { updateBusy: (value) => busy.push(value) },
    );
  await features.open("bugs");
  const page = features.page("bugs"),
    form = descendants(page).find((node) => node.tag === "form");
  descendants(form).find((node) => node.tag === "textarea").value =
    "Опис помилки";
  await form.events.submit({ preventDefault() {} });
  assert.equal(S.busy, false);
  assert.deepEqual(busy, [true, false]);
});

test("schedule edits are available from Telegram instead of a file input", async () => {
  const { features, S } = setup(async () => ({ active: [] }));
  S.mode = "admin";
  await features.open("admin-replacements");
  const page = features.page("admin-replacements");
  assert.match(page.textContent, /\/edit_schedule/);
  assert.equal(descendants(page).some((node) => node.attrs.type === "file"), false);
});

test("bug screenshots still open the authenticated image helper", async () => {
  const images=[];
  const {features,S}=setup(async()=>({items:[{id:8,text:'Помилка',has_photo:true,status:'pending'}]}),
    {openImage:async path=>images.push(path)});
  S.mode='admin';
  await features.open('admin-bugs');
  const photo=descendants(features.page('admin-bugs')).find(node=>node.tag==='button'&&node.textContent.includes('скріншот'));
  assert.ok(photo);await photo.events.click();
  assert.deepEqual(images,['/bugs/8/photo']);
});

test("removed reports cannot open or issue API requests", async()=>{
  const requests=[];
  const {features,S}=setup(async path=>{requests.push(path);return {};});
  S.mode='admin';
  await features.open('admin-reports');
  assert.deepEqual(requests,[]);
  assert.notEqual(S.feature,'admin-reports');
});

test("every feature page action has a real click handler or a submitted form", async () => {
  const { features, S } = setup(async () => ({
    items: [],
    subjects: [],
    users: [],
    sessions: [],
    entries: [],
    active: [],
    archived: [],
    statistics: {},
  }));
  S.mode = "admin";
  for (const key of [
    "create",
    "proposals",
    "bugs",
    "help",
    "admin-history",
    "admin-group",
    "admin-subjects",
    "admin-replacements",
    "admin-saturdays",
    "owner",
    "admin-admins",
    "admin-bugs",
    "admin-proposals",
  ]) {
    await features.open(key);
    const nodes = descendants(features.page(key));
    for (const button of nodes.filter((node) => node.tag === "button")) {
      assert.ok(
        typeof button.events.click === "function" ||
          (button.attrs.type === "submit" &&
            nodes.some(
              (node) =>
                node.tag === "form" &&
                descendants(node).includes(button) &&
                typeof node.events.submit === "function",
            )),
        key + ": " + button.textContent,
      );
    }
  }
});

test("admin group keeps search and student actions without a manual add form", async () => {
  const { features, S } = setup(async () => ({
    users: [{ id: 1, name: "Тестовий студент", telegram_id: -1 }],
  }));
  S.mode = "admin";
  await features.open("admin-group");
  const page = features.page("admin-group");
  const nodes = descendants(page);
  assert.equal(nodes.some(node => node.tag === "form"), false);
  assert.ok(nodes.some(node => node.attrs.placeholder === "Пошук за ПІБ"));
  assert.ok(nodes.some(node => node.attrs["aria-label"] === "Змінити ПІБ"));
  assert.match(page.textContent, /Тестовий студент/);
});

test("empty replacement lists never render a literal null action", async () => {
  const { S, features } = setup(async () => ({ active: [], archived: [] }));
  S.mode = "admin";
  await features.open("admin-replacements");
  assert.ok(!features.page("admin-replacements").textContent.includes("null"));
});

test("admin session participants open a focused detail including an empty state", async () => {
  const sessions = [
    { id: 11, subject: "Тестовий модуль Гама", status: "open" },
    { id: 12, subject: "Інший предмет", status: "archived" },
  ];
  const { features, S } = setup(async (path) => ({
    sessions,
    entries: [],
    session_id: path.includes("sid=") ? Number(path.split("sid=")[1]) : null,
  }));
  S.mode = "admin";
  await features.open("admin-history");
  const section = descendants(features.page("admin-history")).find(node => node.attrs.class === "history-subject" && node.textContent.includes("Тестовий модуль Гама"));
  const button = descendants(section).find(node => node.tag === "button" && node.textContent === "Учасники сесії");
  await button.events.click();
  const page = features.page("admin-history");
  assert.match(page.textContent, /Тестовий модуль Гама/);
  assert.match(page.textContent, /У цій сесії ще немає учасників/);
  assert.doesNotMatch(page.textContent, /Інший предмет/);
  const back = descendants(page).find(
    (node) => node.tag === "button" && node.textContent === "До списку сесій",
  );
  assert.ok(back);
  await back.events.click();
  assert.match(features.page("admin-history").textContent, /Інший предмет/);
});

test("working Saturdays keep past dates in a read-only archive", async () => {
  const { features, S } = setup(async () => ({
    items: [
      { date: "2026-11-07", source_day: "tuesday", week_type: "numerator" },
    ],
    archived: [
      { date: "2026-10-31", source_day: "monday", week_type: "denominator" },
    ],
  }));
  S.mode = "admin";
  await features.open("admin-saturdays");
  const page = features.page("admin-saturdays");
  const archive = descendants(page).find((node) => node.tag === "details");
  assert.ok(archive);
  assert.match(archive.textContent, /2026-10-31/);
  assert.doesNotMatch(archive.textContent, /2026-11-07/);
  assert.equal(
    descendants(archive).filter((node) => node.tag === "button").length,
    0,
  );
  assert.equal(
    descendants(page).filter(
      (node) =>
        node.tag === "button" && node.textContent === "Повідомити групу",
    ).length,
    1,
  );
});

test('open Saturday screen archives past 13:30 using server time without resetting the form',async()=>{
  let clock=Date.parse('2026-10-31T13:29:59+02:00');
  const {features,S,context}=setup(async()=>({server_time:'2026-10-31T13:29:59+02:00',items:[
    {date:'2026-10-31',source_day:'monday',archive_at:'2026-10-31T13:30:00+02:00'},
    {date:'2026-11-07',source_day:'tuesday',archive_at:'2026-11-07T13:30:00+02:00'},
  ],archived:[]}));
  context.Date=class extends Date {static now(){return clock;}};
  S.mode='admin';await features.open('admin-saturdays');
  const page=features.page('admin-saturdays');
  const formDate=descendants(page).find(n=>n.tag==='input'&&n.attrs.type==='date');
  formDate.value='2026-11-21';
  assert.equal(descendants(page).filter(n=>n.tag==='button'&&n.textContent==='Повідомити групу').length,2);
  clock+=2000;features.tick();
  const archive=descendants(page).find(n=>n.tag==='details');
  assert.match(archive.textContent,/2026-10-31/);
  assert.doesNotMatch(archive.textContent,/2026-11-07/);
  assert.equal(descendants(archive).filter(n=>n.tag==='button').length,0);
  assert.equal(descendants(page).filter(n=>n.tag==='button'&&n.textContent==='Повідомити групу').length,1);
  assert.equal(formDate.value,'2026-11-21');
});

test("history groups attempts by stable student identity and renders Kyiv timestamps", async()=>{
 const {features,S}=setup(async()=>({session_id:5,sessions:[{id:5,subject:'ТЕХ',date:'2026-10-31 21:37:45.651405+00:00',status:'archived'}],entries:[
 {id:1,user_id:7,full_name:'Один Студент',status:'completed',created_at:'2026-10-31 20:00:00',completed_at:'2026-10-31T21:38:09.602856+00:00'},
 {id:2,user_id:7,full_name:'Один Студент',status:'completed',created_at:'2026-10-31 21:00:00',completed_at:'2026-10-31T21:39:19Z'},
 {id:3,user_id:8,full_name:'Один Студент',status:'active',position:1,created_at:'2026-07-01 21:30:00'}]}));
 S.mode='admin';await features.open('admin-history');const page=features.page('admin-history');
 assert.equal(descendants(page).filter(n=>n.attrs.class==='card request-card history-person').length,2);
 assert.match(page.textContent,/Учасники сесії · 2/);assert.match(page.textContent,/23:37/);assert.match(page.textContent,/02.07.2026, 00:30/);
 assert.doesNotMatch(page.textContent,/T21:|651405|602856/);assert.match(page.textContent,/Історія записів · 2/);
});

test("deleting a queue requires confirmation and reloads the active list", async () => {
  const writes = [];
  const session = { id: 14, subject: "ТЕХ", status: "open" };
  const { features, S, panels } = setup(async (path, body) => {
    if (body) {
      writes.push(body);
      return { message: "Чергу видалено з активного списку." };
    }
    return {
      sessions: writes.length ? [] : [session],
      entries: [],
      session_id: path.includes("sid=14") ? 14 : null,
    };
  });
  S.mode = "admin";
  S.data.queues = [session, { id: 15, subject: "Інша черга" }];
  await features.open("admin-history", false, "?sid=14");
  const remove = descendants(features.page("admin-history")).find(n => n.tag === "button" && n.textContent === "Видалити чергу");
  remove.events.click();
  assert.equal(writes.length, 0);
  const form = descendants(panels[0]).find(n => n.tag === "form");
  await form.events.submit({ preventDefault() {} });
  assert.deepEqual(writes.map(body => [body.action, body.session_id]), [["delete", 14]]);
  assert.doesNotMatch(features.page("admin-history").textContent, /ТЕХ/);
  assert.deepEqual(Array.from(S.data.queues, queue => queue.id), [15]);
});


test("queue details delete only the confirmed queue and reload the admin list", async () => {
  const session = { id: 14, subject: "ТЕХ", teacher: "Викладач", status: "closed" };
  const survivor = { id: 15 };
  const writes = [];
  let reloads = 0;
  const { features, S, panels } = setup(async (path, body) => {
    writes.push([path, body.action, body.session_id]);
    return { message: "Чергу видалено." };
  }, { load: async () => {
    reloads++;
    assert.equal(S.queue, null);
    assert.equal(S.tab, "admin");
    assert.deepEqual(Array.from(S.data.queues), [survivor]);
  }});
  S.mode = "admin";
  S.feature = null;
  S.queue = session;
  S.data.queues = [session, survivor];
  features.confirmQueueDeletion(session);
  assert.match(panels[0].textContent, /Підтвердити/);
  assert.equal(writes.length, 0);
  await descendants(panels[0]).find(n => n.tag === "form").events.submit({ preventDefault() {} });
  assert.deepEqual(writes, [["/admin/manage/history", "delete", 14]]);
  assert.equal(reloads, 1);
});
