"use strict";
/* Картка черги: дії студента, здача на парі, форми робіт і адмінські дії з учасником. */
window.createPI231Queue = function ({S, badge, btn, closeSheet, confirmSheet, consultation, design, el, features, icon, isAdmin, labText, mutate, reference, sheet, small, tg, toast}) {
  function queuePage() {
    const q = S.queue,
      own = q.entries.find((e) => e.is_me),
      controls = el("div", { class: "queue-tools" }),
      otherActions = el('div',{class:'action-stack'}),
      dock = el('div',{class:'queue-dock'});
    const canMarkLabs = q.labs.length && (!consultation(q) || own?.labs?.length);
    if (own) {
      const resultActions = !q.lesson || q.lesson.own?.state === 'serving' ? dock : otherActions;
      resultActions.append(
        btn(
          [icon('check'), canMarkLabs
            ? "Позначити здані роботи"
            : consultation(q) ? "Завершити консультацію" : "Завершити запис"],
          () => {
            if (q.labs.length && own.labs?.length > 1) completionForm(q, own);
            else mutate("/queues/" + q.id + "/complete", reference(own));
          },
          "button primary",
        ),
      );
      if (q.labs.length)
        otherActions.append(
          btn([icon('code-slash'),"Роботи і час"], () => labForm(q, own), "button secondary"),
        );
      otherActions.append(
        el(
          "div",
          { class: "button-row" },
          btn(
            [icon('up'),own.swap_wish === "higher" ? "Зняти «хочу вище»" : "Хочу вище"],
            () =>
              mutate("/queues/" + q.id + "/wish", {
                ...reference(own),
                wish: own.swap_wish === "higher" ? null : "higher",
                remove_only: own.swap_wish === "higher" ? "higher" : undefined,
              }),
            "button secondary",
          ),
          btn(
            [icon('down'),own.swap_wish === "lower" ? "Зняти «хочу нижче»" : "Хочу нижче"],
            () =>
              mutate("/queues/" + q.id + "/wish", {
                ...reference(own),
                wish: own.swap_wish === "lower" ? null : "lower",
                remove_only: own.swap_wish === "lower" ? "lower" : undefined,
              }),
            "button secondary",
          ),
        ),
      );
      otherActions.append(btn([icon('swap'),'Запропонувати обмін'],()=>{
        const panel=sheet('Обмін місцями','Натисніть на учасника у списку, щоб запропонувати обмін. На відповідь є 10 хвилин.');
        panel.append(btn('Обрати учасника',()=>{closeSheet();document.querySelector('.entry-list')?.scrollIntoView({behavior:'smooth',block:'start'});},'button primary'));
      },'button secondary'));
      otherActions.append(
        btn(
          [icon('close'),"Вийти з черги"],
          () =>
            confirmSheet(
              "Вийти з черги?",
              "Поточне місце буде звільнено.",
              () => mutate("/queues/" + q.id + "/leave", reference(own)),
            ),
          "text-button danger",
        ),
      );
    } else if (q.status === "open" && !isAdmin()) {
      dock.append(q.capacity && q.count >= q.capacity
        ? el('p', {class: 'notice'}, 'Усі місця зайняті. Записатися можна, коли хтось вийде з черги.')
        : btn([icon('plus'),"Стати в чергу"], () => labForm(q), "button primary queue-join-action"));
    }
    if (q.lesson) {
      const ownState = q.lesson.own;
      const summary = el('section', {class:'card action-stack'},
        el('strong',{},'Здача на парі активна'),
        small('На підтвердження присутності та виклику — 10 хвилин.'),
        q.lesson.collecting ? small('Збираємо присутність до '+new Date(q.lesson.check_in_until*1000).toLocaleTimeString('uk-UA',{timeZone:'Europe/Kyiv',hour:'2-digit',minute:'2-digit'})+' або до відповіді всіх. Перший виклик — за порядком черги.') : null,
        small('Присутніх викликаємо за збереженою чергою. «Не готовий» одразу пропускає до наступного.'),
        small('До '+new Date(q.lesson.ends_at*1000).toLocaleTimeString('uk-UA',{hour:'2-digit',minute:'2-digit'})),
        q.lesson.current_name ? small('Викликано / зараз здає: '+q.lesson.current_name) : small('Очікуємо готових студентів.'),
        ownState ? small(q.lesson.states[String(own.id)] || '') : null,
        q.lesson.people_ahead != null ? small('Людей попереду: '+q.lesson.people_ahead) : null);
      if (ownState) {
        const answer = (response, minutes) => mutate('/queues/'+q.id+'/attendance', {token:ownState.token,response,minutes});
        const durationForm = (response) => {
          const panel=sheet(response==='extend'?'Ще здаю':'Час підходу',
            response==='extend'?'Скільки додаткових хвилин потрібно?':'Скільки хвилин плануєте здавати?');
          const minutes=el('input',{type:'number',min:1,max:240,step:1,value:10,required:true,'aria-label':'Тривалість у хвилинах'});
          const form=el('form',{},minutes,el('button',{type:'submit',class:'button primary'},'Підтвердити час'));
          form.addEventListener('submit',event=>{event.preventDefault();answer(response,Number(minutes.value));});
          panel.append(form);
        };
        if (ownState.state === 'serving') {
          const clock = value => new Date(value*1000).toLocaleTimeString('uk-UA',{timeZone:'Europe/Kyiv',hour:'2-digit',minute:'2-digit'});
          if(ownState.turn_due>0) summary.append(small('Нагадування про завершення о '+clock(ownState.turn_due)));
          else if(ownState.turn_due===0) summary.append(small(ownState.deadline
            ? 'Підтвердьте завершення або продовжіть час до '+clock(ownState.deadline)
            : 'Ваш час минув. Завершили чи ще здаєте? На відповідь після повідомлення — 10 хвилин.'));
          otherActions.append(btn('Ще здаю — додати час',()=>durationForm('extend'),'button secondary'));
        }
        if (q.status !== 'paused' && ownState.state === 'called') summary.append(
          btn('Готовий здавати',()=>own.planned_minutes?answer('ready'):durationForm('ready'),'button primary'),
          btn('Не готовий, пропустити мене',()=>answer('skip'),'button secondary'));
        else if (q.status !== 'paused' && !['called', 'serving'].includes(ownState.state)) {
          summary.append(
          ownState.state === 'present'
            ? btn('Поки не готовий, пропустити мене',()=>answer('skip'),'button secondary')
            : btn(['not_ready','skipped'].includes(ownState.state)?'Вже готовий, повернути до виклику':'Я вже на місці',()=>answer('present'),'button primary'));
          (ownState.state === 'pending' ? summary : otherActions).append(
          btn('Запізнююсь',()=>{
            const panel=sheet('Запізнююсь','Через скільки хвилин будете? Місце зберігається, інші поки можуть здавати.');
            const minutes=el('input',{type:'number',min:1,max:240,step:1,value:10,required:true,'aria-label':'Хвилин до приходу'});
            const form=el('form',{},minutes,el('button',{type:'submit',class:'button primary'},'Підтвердити запізнення'));
            form.addEventListener('submit',event=>{event.preventDefault();answer('late',Number(minutes.value));});panel.append(form);
          },'button secondary'),
          btn('На цій парі не буду',()=>answer('absent'),'button secondary'));
        }
      }
      controls.append(summary);
    }
    if (own && canMarkLabs)
      (!q.lesson || q.lesson.own?.state === 'serving' ? dock : otherActions).append(btn('Завершити підхід',()=>confirmSheet(
        'Завершити підхід?', 'Решта робіт збережеться, а ви перейдете в кінець черги.',
        ()=>mutate('/queues/'+q.id+'/finish-turn',reference(own))),'button secondary'));
    if (isAdmin() && q.status !== 'archived') controls.append(controlPanel(q));
    const readyIds = new Set(q.lesson?.ready_ids || []);
    let previousGroup = null;
    const entries = q.entries.flatMap((row) => {
      const group = q.lesson ? (readyIds.has(row.id) ? 'На місці — порядок виклику'
        : row.vacant ? 'Вільні місця' : 'Поки пропускаємо — місця збережені') : null;
      const heading = group && group !== previousGroup
        ? el('h3',{class:'queue-group-heading'},group) : null;
      previousGroup = group;
      const action = isAdmin()
        ? () => adminEntryForm(q, row)
        : own && !row.is_me && !row.vacant
          ? () =>
              confirmSheet(
                "Запропонувати обмін?",
                row.name + ". На відповідь є 10 хвилин.",
                () =>
                  mutate("/queues/" + q.id + "/swap", {
                    ...reference(own),
                    target_entry_id: row.id,
                    target_revision: row.entry_revision,
                    target_position: row.position,
                    sender_position: own.position,
                  }),
              )
          : null;
      const entry = el(
        action ? "button" : "div",
        {
          class: "entry " + (row.is_me ? "self" : ""),
          ...(action ? { type: "button", onclick: action } : {}),
        },
        el(
          "span",
          { class: "position" },
          row.position,
        ),
        el('span',{class:'entry-avatar','aria-hidden':true},row.vacant ? '+' : row.name.split(' ').filter(Boolean).map(n=>n[0]).slice(0,2).join('')),
        el(
          "div",
          { class: "entry-info" },
          el(
            "strong",
            {},
            row.name,
            row.is_me ? el("span", { class: "you" }, "ви") : null,
          ),
          q.lesson?.states[String(row.id)] ? small(q.lesson.states[String(row.id)]) : null,
          row.swap_wish
            ? badge(row.swap_wish === "higher" ? "Хоче вище ↑" : "Хоче нижче ↓")
            : null,
          q.labs.length
            ? el("small", {}, labText(row) || "Лабораторні не вказані")
            : null,
          isAdmin() && row.telegram_id > 0
            ? el("small", { class: "id-label" }, "ID: " + row.telegram_id)
            : null,
        ),
        !isAdmin() && row.wait_minutes > 0
          ? el('span', {class: 'entry-wait', 'aria-label': 'Орієнтовне очікування '+row.wait_minutes+' хв'}, '≈ '+row.wait_minutes+' хв') : null,
        action ? icon(isAdmin() ? "admin" : "swap") : null,
      );
      return heading ? [heading, entry] : [entry];
    });
    return design.queuePage(q,own,entries,controls,dock,otherActions);
  }
  function controlPanel(q) {
    const change = (action, extra) => mutate('/admin/queues/'+q.id, {action, ...extra});
    const nextId = (q.lesson?.ready_ids || []).find(id => !/^(Викликано|Зараз здає)/.test(q.lesson.states[String(id)] || ''));
    const next = q.entries.find(row => row.id === nextId);
    return el('section', {class: 'card control-panel'}, el('h2', {}, 'Керування чергою'),
      next ? btn('Викликати наступного: '+next.name, () => callEntry(q, next), 'button primary') : null,
      el('div', {class: 'button-row'},
        q.status === 'open' ? btn('Призупинити', () => change('pause'), 'button secondary')
          : btn(q.status === 'paused' ? 'Відновити' : 'Відкрити запис', () => change('resume'), 'button primary'),
        q.status === 'closed' ? btn('Призупинити', () => change('pause'), 'button secondary')
          : btn('Закрити запис', () => change('close'), 'button secondary')),
      el('div', {class: 'button-row'},
        btn('Додати студентів', () => addStudentsForm(q), 'button secondary'),
        btn('Опис і ліміт', () => settingsForm(q), 'button secondary'),
        btn('Історія записів', () => features.open('admin-history', false, '?sid='+q.id), 'button secondary'),
        btn('В архів', () => confirmSheet('Завершити чергу?', 'Активні записи закриються, історія збережеться. Відкрити цю чергу знову не вийде.', () => change('archive')), 'button secondary')),
      btn('Видалити чергу', () => features.confirmQueueDeletion(q), 'text-button danger'));
  }
  function callEntry(q, row) {
    return mutate('/admin/entries/'+row.id, {action: 'attendance', response: 'call', run_id: q.lesson.id, revision: row.entry_revision});
  }
  function settingsForm(q) {
    const description = el('textarea', {rows: 3, maxlength: 300, placeholder: 'Наприклад: здаємо в ауд. 231, звіт роздрукований'}, q.description || '');
    const capacity = el('input', {type: 'number', min: 1, max: 100, step: 1, inputmode: 'numeric', value: q.capacity ?? '', placeholder: 'Без ліміту'});
    const form = el('form', {}, el('label', {class: 'field'}, 'Опис для студентів', description),
      el('label', {class: 'field'}, 'Найбільша кількість учасників', capacity),
      el('button', {type: 'submit', class: 'button primary'}, 'Зберегти'));
    form.addEventListener('submit', event => {
      event.preventDefault();
      mutate('/admin/queues/'+q.id, {action: 'settings', description: description.value.trim(),
        capacity: capacity.value ? Number(capacity.value) : null});
    });
    sheet('Опис і ліміт', 'Записані студенти залишаться в черзі, навіть якщо ліміт менший.').append(form);
  }
  function choices(labs, selected = []) {
    return el(
      "div",
      { class: "lab-grid" },
      labs.map((lab) =>
        el(
          "label",
          { class: "lab-choice" },
          el("input", {
            type: "checkbox",
            value: lab.number,
            checked: selected.includes(lab.number),
          }),
          el(
            "span",
            {},
            el("b", {}, "№" + lab.number),
            el("small", {}, lab.title || "Лабораторна"),
            el("em", {}, "до " + lab.max_minutes + " хв"),
          ),
        ),
      ),
    );
  }
  function selectedIn(node) {
    return [...node.querySelectorAll("input[type=checkbox]:checked")].map((n) =>
      Number(n.value),
    );
  }
  function labForm(q, own) {
    if(!own) return design.joinWizard(q);
    const panel = sheet(
        own ? "Роботи і час" : "Запис на здачу",
        q.labs.length
          ? "Оберіть роботи й приблизний час. Місце займеться після підтвердження."
          : "Це запис без лабораторних та часових лімітів.",
      ),
      form = el("form");
    let grid, minutes, cap;
    if (q.labs.length) {
      grid = choices(
        q.labs.filter((lab) => !own?.passed_labs?.includes(lab.number)),
        own?.labs || [],
      );
      form.append(grid);
      minutes = el("input", {
        type: "number",
        min: 5,
        step: 1,
        required: true,
        inputmode: "numeric",
        value: own?.planned_minutes || 10,
        "aria-label": "Час здачі у хвилинах",
      });
      cap = el("p", { class: "notice" });
      const update = () => {
        const selected = selectedIn(grid),
          maximum = q.labs
            .filter((l) => selected.includes(l.number))
            .reduce((sum, l) => sum + l.max_minutes, 0);
        cap.textContent = selected.length
          ? "Можна вказати від 5 до " + maximum + " хв."
          : "Оберіть щонайменше одну лабораторну.";
        minutes.max = maximum;
      };
      grid.addEventListener("change", update);
      update();
      form.append(
        el("label", { class: "field" }, "Час здачі, хв", minutes),
        cap,
      );
    }
    let place;
    if (!own && q.can_pick_position) {
      place = el("input", {
        type: "number",
        min: 1,
        step: 1,
        max: 100,
        inputmode: "numeric",
        placeholder: "У кінець черги",
      });
      form.append(
        el("label", { class: "field" }, "Місце (необов’язково)", place),
      );
    }
    form.append(
      el(
        "button",
        { type: "submit", class: "button primary" },
        own ? "Зберегти зміни" : "Підтвердити запис",
      ),
    );
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      const labs = grid ? selectedIn(grid) : [];
      if (q.labs.length && !labs.length) {
        toast("Оберіть хоча б одну лабораторну.", true);
        return;
      }
      mutate("/queues/" + q.id + (own ? "/edit" : "/join"), {
        ...(own ? reference(own) : {}),
        ...(q.labs.length ? { labs, minutes: Number(minutes.value) } : {}),
        ...(!own && place?.value ? { position: Number(place.value) } : {}),
      });
    });
    panel.append(form);
  }
  function completionForm(q, own) {
    const panel = sheet(
        "Що вдалося здати?",
        "Позначте фактично здані роботи. З рештою ви залишитеся на своєму місці.",
      ),
      grid = choices(q.labs.filter((l) => own.labs.includes(l.number)));
    panel.append(
      grid,
      btn(
        "Здано всі вибрані роботи",
        () =>
          mutate("/queues/" + q.id + "/complete", {
            ...reference(own),
            labs: own.labs,
          }),
        "button secondary",
      ),
      btn(
        "Підтвердити здачу",
        () => {
          const labs = selectedIn(grid);
          if (!labs.length) {
            toast("Позначте здані лабораторні.", true);
            return;
          }
          mutate("/queues/" + q.id + "/complete", { ...reference(own), labs });
        },
        "button primary",
      ),
    );
  }
  function banForm(userId, name) {
    const panel = sheet(
        "Тимчасовий бан",
        name + ". Студента буде прибрано з активних черг.",
      ),
      days = el("input", {
        type: "number",
        min: 1,
        max: 36500,
        value: 1,
        required: true,
        step: 1,
        inputmode: "numeric",
      }),
      form = el(
        "form",
        {},
        el("label", { class: "field" }, "На скільки днів?", days),
        el(
          "button",
          { type: "submit", class: "button primary" },
          "Підтвердити бан",
        ),
      );
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      mutate("/admin/users/" + userId, {
        action: "ban",
        days: Number(days.value),
      });
    });
    panel.append(form);
  }
  function adminEntryForm(q, row) {
    const panel = sheet(
        row.name,
        "Місце №" +
          row.position +
          (row.telegram_id > 0 ? " · ID: " + row.telegram_id : ""),
      ),
      position = el("input", {
        type: "number",
        min: 1,
        step: 1,
        value: row.position,
        required: true,
        inputmode: "numeric",
      }),
      move = el(
        "form",
        {},
        el("label", { class: "field" }, "Перемістити на місце", position),
        el(
          "button",
          { type: "submit", class: "button secondary" },
          "Перемістити",
        ),
      );
    move.addEventListener("submit", (event) => {
      event.preventDefault();
      mutate("/admin/entries/" + row.id, {
        action: "move",
        revision: row.entry_revision,
        position: Number(position.value),
      });
    });
    panel.append(move);
    if (!row.vacant) panel.append(btn('У кінець черги', () => mutate('/admin/entries/'+row.id,
      {action: 'move-end', revision: row.entry_revision}), 'button secondary'));
    if(q.lesson && !row.vacant) {
      const correct = response => mutate('/admin/entries/'+row.id,{action:'attendance',response,run_id:q.lesson.id,revision:row.entry_revision});
      panel.append(small(q.lesson.states[String(row.id)] || 'Оновіть чергу'),
        q.status === 'paused' ? null : btn('Викликати', () => callEntry(q, row), 'button primary'),
        btn('Підтвердити присутність',()=>correct('present'),'button secondary'),
        btn('Пропустити на цій парі',()=>correct('skipped'),'button secondary'),
        btn('Завершити підхід з рештою робіт',()=>correct('finish'),'button secondary'));
    }
    if (!row.vacant)
      panel.append(
        btn(
          "Позначити здачу",
          () =>
            mutate("/admin/entries/" + row.id, {
              action: "complete",
              revision: row.entry_revision,
            }),
          "button primary",
        ),
        btn(
          "Тимчасовий бан",
          () => banForm(row.user_id, row.name),
          "button secondary",
        ),
      );
    panel.append(
      btn(
        "Видалити з черги",
        () =>
          confirmSheet("Видалити запис?", row.name, () =>
            mutate("/admin/entries/" + row.id, {
              action: "remove",
              revision: row.entry_revision,
            }),
          ),
        "text-button danger",
      ),
    );
  }
  function addStudentsForm(q) {
    const panel = sheet(
        "Додати студентів",
        "Кожне прізвище та ім’я — з нового рядка. Буде додано в кінець черги.",
      ),
      names = el("textarea", {
        rows: 5,
        maxlength: 4000,
        required: true,
        "aria-label": "Список студентів",
      }),
      form = el(
        "form",
        {},
        el("label", { class: "field" }, "Прізвище та ім’я", names),
        el(
          "button",
          { type: "submit", class: "button primary" },
          "Додати студентів",
        ),
      );
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      mutate("/admin/queues/" + q.id, {
        action: "add_students",
        names: names.value
          .split(/\r?\n/)
          .map((n) => n.trim())
          .filter(Boolean),
      });
    });
    panel.append(form);
  }
  return {queuePage, labForm, completionForm, adminEntryForm};
};
