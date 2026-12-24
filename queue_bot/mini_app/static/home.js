"use strict";
/* Головна (студента й координатора), «Мої лабораторні» та «Моя група». */
window.createPI231Home = function (H, {glyph, button, badge, card, heading, go, unique, lessonNames, lessonRooms, cancelledLesson, queueSection, queueStatus, placeBlock, turnText}) {
  const {S, el, btn, small, api, openFeature, openQueue, consultation, labText, isAdmin, render} = H;
  const section = (title, action, ...content) =>
    el('section', {}, el('div', {class: 'section-heading'}, el('h2', {}, title), action), ...content);
  const rowLink = (icon, title, note, action) => btn([
    el('span', {class: 'subject-icon'}, glyph(icon)),
    el('div', {}, el('strong', {}, title), note ? small(note) : null), glyph('chevron-right')], action, '');
  const openSchedule = date => { S.scheduleDate = date; go('schedule'); };

  function placeHero(queue) {
    if (!queue) return el('section', {class: 'hero hero-empty'},
      el('h2', {}, 'Ви ще не записані в жодну чергу'),
      el('p', {class: 'muted'}, S.data.queues.length ? 'Відкритих черг: ' + S.data.queues.length + '.' : 'Коли відкриють чергу, вона з’явиться тут.'),
      S.data.queues.length ? button('Обрати чергу', () => go('queues'), 'primary') : null);
    const turn = turnText(queue);
    const ahead = queue.lesson?.people_ahead ?? queue.wait?.people_ahead;
    const works = consultation(queue) ? 'Консультація' : labText({labs: queue.my_labs, planned_minutes: queue.my_planned_minutes});
    return btn([
      el('span', {class: 'hero-top'}, el('span', {}, el('strong', {}, queue.subject), small(queue.teacher)),
        queue.status === 'open' ? glyph('chevron-right') : queueStatus(queue)),
      placeBlock({position: queue.my_position, ahead, title: turn, turn,
        note: queue.lesson?.own?.state === 'called' ? 'Підтвердьте готовність' : works}),
    ], () => openQueue(queue.id), 'hero' + (turn ? ' turn' : ''));
  }

  function notices(own) {
    const items = [
      S.data.swaps.length ? rowLink('arrow-left-right', 'Вам пропонують обмін', 'На відповідь є 10 хвилин', () => go('swaps')) : null,
      ...own.filter(queue => queue.status === 'paused').map(queue =>
        rowLink('pause-circle', 'Чергу призупинено', queue.subject, () => openQueue(queue.id))),
      (S.data.today_slots || []).some(slot => slot.lessons.some(item => item.is_replacement))
        ? rowLink('calendar2-week', 'Сьогодні є заміни', 'Перевірте розклад', () => openSchedule(S.data.today)) : null,
    ].filter(Boolean);
    return items.length ? el('section', {'aria-label': 'Важливе'}, el('div', {class: 'card settings-list'}, items)) : null;
  }

  function nextLesson() {
    const lesson = S.data.next_lesson;
    if (!lesson) return section('Розклад', null, el('div', {class: 'card settings-list'},
      rowLink('calendar3', 'Немає запланованих пар', 'Відкрити розклад', () => openSchedule(S.data.today))));
    const rooms = lessonRooms(lesson.lessons);
    const day = new Date(lesson.date + 'T12:00:00Z').toLocaleDateString('uk-UA', {day: 'numeric', month: 'long', timeZone: 'Europe/Kyiv'});
    const cancelled = lesson.lessons.every(item => cancelledLesson(item.subject));
    return section(lesson.exam_time ? 'Екзамен' : lesson.ongoing ? 'Пара триває' : 'Найближча пара',
      button('Розклад', () => openSchedule(S.data.today), 'ghost'),
      btn([
        el('time', {}, lesson.startTime, lesson.exam_time ? null : small('до ' + lesson.endTime)),
        el('div', {}, el('strong', {}, lessonNames(lesson.lessons)),
          small([lesson.date === S.data.today ? 'Сьогодні' : day, rooms.length ? 'Ауд. ' + rooms.join(' / ') : null].filter(Boolean).join(', ')),
          cancelled ? badge('Скасовано', 'danger') : lesson.lessons.some(item => item.is_replacement) ? badge('Заміна', 'warning') : null),
        glyph('chevron-right')], () => openSchedule(lesson.date), 'next-lesson'));
  }

  const mark = {graded: 'on', passed: 'on', partial: 'half', missing: ''};
  const track = works => el('span', {class: 'track', 'aria-hidden': 'true'}, works.map(work => el('i', {class: mark[work.status]})));
  function labProgress() {
    const labs = S.data.labs;
    if (!labs?.total) return null;
    const shown = [...labs.subjects].sort((a, b) => (b.total - b.done) - (a.total - a.done)).slice(0, 4);
    return section('Лабораторні', button('Усі роботи', () => go('labs'), 'ghost'),
      btn([
        el('strong', {}, labs.done === labs.total ? 'Усе здано' : 'Здано ' + labs.done + ' з ' + labs.total),
        shown.map(subject => el('span', {class: 'lab-line'},
          el('span', {}, el('span', {}, subject.name), el('b', {}, subject.done + ' / ' + subject.total)), track(subject.works))),
      ], () => go('labs'), 'lab-summary'));
  }

  function recentGrades() {
    if (!S.data.recent_grades?.length) return null;
    return section('Останні оцінки', button('Журнал', () => go('journal'), 'ghost'),
      el('div', {class: 'card home-grade-list'}, S.data.recent_grades.map(item => btn([
        el('span', {class: 'home-grade-copy'}, el('strong', {}, item.subject), small(item.work)),
        el('strong', {class: 'home-grade-value' + (Number.isNaN(Number(String(item.grade).replace(',', '.'))) ? ' word' : '')}, item.grade),
      ], () => openFeature('journal', false, '?subject=' + encodeURIComponent(item.subject_key)), 'home-grade'))));
  }

  function homePage() {
    if (isAdmin()) return coordinatorPage();
    const own = S.data.queues.filter(queue => queue.my_position != null)
      .sort((a, b) => Boolean(turnText(b)) - Boolean(turnText(a)));
    const available = S.data.queues.filter(queue => queue.my_position == null && queue.status === 'open').slice(0, 3);
    return el('main', {class: 'page make-home'},
      placeHero(own[0]), notices(own),
      own.length > 1 ? queueSection('Інші записи', own.slice(1)) : null,
      nextLesson(),
      available.length ? queueSection('Можна записатися', available) : null,
      labProgress(), recentGrades());
  }

  function coordinatorPage() {
    const active = S.data.queues.filter(queue => queue.lesson);
    const manage = [
      ['admin-group', 'Студенти', 'person-lines-fill'], ['admin-subjects', 'Предмети й викладачі', 'book'],
      ['admin-replacements', 'Заміни в розкладі', 'calendar2-week'], ['admin-saturdays', 'Робочі суботи', 'calendar-check'],
      ...(S.data.me.is_owner ? [['admin-bugs', 'Звернення студентів', 'inbox'], ['owner', 'Налаштування власника', 'gear']] : []),
    ];
    return el('main', {class: 'page make-home'},
      active.length ? section('Зараз здають', null, el('div', {class: 'card settings-list'}, active.map(queue =>
        rowLink('people', queue.subject, queue.lesson.current_name || 'Очікуємо готових студентів', () => openQueue(queue.id))))) : null,
      S.data.queues.length ? queueSection('Поточні черги', S.data.queues.slice(0, 4))
        : el('section', {class: 'hero hero-empty'}, el('h2', {}, 'Поточних черг немає'),
          button('Створити чергу', () => openFeature('create'), 'primary', 'plus-lg')),
      section('Керування групою', null, el('div', {class: 'card settings-list'},
        manage.map(([key, title, icon]) => rowLink(icon, title, null, () => go(key))))),
      nextLesson());
  }

  let openedSubject = null;
  function labsPage() {
    const labs = S.data.labs;
    const page = el('main', {class: 'page'}, heading('Мої лабораторні', null, H.goBack));
    if (!labs?.total) {
      page.append(el('div', {class: 'empty-state'}, glyph('code-slash'), el('h3', {}, 'Робіт ще немає'),
        el('p', {}, 'Перелік з’явиться, коли в журнал додадуть лабораторні.')));
      return page;
    }
    page.append(el('p', {class: 'muted'}, 'Здано ' + labs.done + ' з ' + labs.total + '. Роботу зараховано, якщо є оцінка або позначка здачі в черзі.'),
      el('div', {class: 'list'}, labs.subjects.map(subject => {
        const expanded = openedSubject === subject.key;
        return el('section', {class: 'card lab-subject'},
          el('button', {type: 'button', 'aria-expanded': String(expanded), onclick: () => {
            openedSubject = expanded ? null : subject.key;
            render();
          }}, el('span', {}, el('span', {}, subject.name), el('b', {}, subject.done + ' / ' + subject.total)), track(subject.works)),
          expanded ? el('ul', {class: 'lab-works'}, subject.works.map(work => el('li', {}, el('span', {}, work.title),
            work.grades.length ? el('strong', {}, work.grades.join(', ')) : el('span', {class: work.status}, work.status_label)))) : null);
      })),
      button('Відкрити журнал', () => go('journal'), 'secondary'));
    return page;
  }

  async function loadGroup() {
    S.groupInfo = {loading: true};
    try { S.groupInfo = await api('/group'); }
    catch (error) { S.groupInfo = {error: error.message}; }
    if (S.tab === 'group' && !S.feature && !S.queue) render();
  }
  function groupPage() {
    if (!S.groupInfo) void loadGroup();
    const info = S.groupInfo;
    const page = el('main', {class: 'page'}, heading('Моя група', null, H.goBack));
    if (info.loading) page.append(el('div', {class: 'loading', role: 'status'}, el('span', {class: 'spinner'}), 'Завантажуємо…'));
    else if (info.error) page.append(el('p', {class: 'notice error', role: 'alert'}, info.error),
      button('Спробувати знову', () => { S.groupInfo = null; render(); }, 'primary'));
    else {
      const subgroups = unique(info.members.map(member => member.subgroup)).sort();
      const list = members => el('ul', {class: 'card member-list'}, members.map((member, index) =>
        el('li', {}, el('span', {}, index + 1), el('span', {}, member.name, member.is_me ? el('span', {class: 'you'}, 'ви') : null, member.role ? el('small', {}, member.role) : null))));
      page.append(el('p', {class: 'muted'}, info.name + ', студентів: ' + info.members.length));
      subgroups.forEach(number => page.append(section('Підгрупа ' + number, null, list(info.members.filter(member => member.subgroup === number)))));
      const rest = info.members.filter(member => !member.subgroup);
      if (rest.length) page.append(section(subgroups.length ? 'Без підгрупи' : 'Студенти', null, list(rest)));
    }
    return page;
  }
  return {homePage, labsPage, groupPage};
};
