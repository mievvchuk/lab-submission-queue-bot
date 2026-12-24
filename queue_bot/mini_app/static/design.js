"use strict";
/* Спільні елементи інтерфейсу, навігація та екрани черг, профілю й входу. */
window.createPI231Design = function (H) {
  const {S, el, btn, small, api, sheet, closeSheet, navigate, openFeature, openQueue,
    avatarFace, consultation, labText, pairPlanText, isAdmin, render, toast} = H;
  const glyph = name => el('i', {class:'bi bi-'+name, 'aria-hidden':'true'});
  const button = (text, action, variant='primary', name) => btn([name ? glyph(name) : null,text],action,'btn btn-'+variant);
  const badge = (text,tone='neutral') => el('span',{class:'badge badge-'+tone},text);
  const card = (cls,...children) => el('section',{class:'card '+cls},...children);
  const heading = (title,action,onBack) => el('header',{class:'page-header'},
    onBack ? el('button',{type:'button',class:'icon-button','aria-label':'Назад',onclick:onBack},glyph('arrow-left')) : null,
    el('div',{},el('h1',{},title)),action);
  const ownQueues = () => S.data.queues.filter(q=>q.my_position != null);
  const initials = name => (name||'ПІ').split(' ').filter(Boolean).map(x=>x[0]).slice(0,2).join('');
  const subjectIcon = name => /машин/i.test(name)?'cpu':/інтернет/i.test(name)?'globe2':/курсов/i.test(name)?'mortarboard':/людин|людон/i.test(name)?'person-workspace':'code-slash';
  const studentTabs = [
    ['home', 'Головна', 'house'],
    ['queues', 'Черга', 'people'],
    ['journal', 'Журнал', 'journal-bookmark'],
    ['profile', 'Профіль', 'person'],
  ];
  // Керування групою відкривається з «Головної» лише в режимі адміністратора.
  const adminTabs = studentTabs.map(tab => tab[0] === 'queues' ? ['admin', 'Черга', 'people'] : tab);
  const tabOf = page => ({'admin-history': 'admin', schedule: 'home', labs: 'home', owner: 'home'})[page]
    || (page.startsWith('admin-') ? 'home' : 'profile');
  const queueTab = () => isAdmin() ? 'admin' : 'queues';
  const go = key => {
    if (S.busy || (S.loading && !S.scheduleLoading)) return;
    if (key === 'journal' || key === 'owner' || key === 'bugs' || key.startsWith('admin-')) return openFeature(key);
    navigate(key);
  };
  function switchMode() {
    if (S.busy || S.loading || !S.data?.me?.is_admin) return;
    S.mode = isAdmin() ? 'student' : 'admin';
    go('home');
  }
  let nav = null, navMode = null;
  function navigation() {
    const admin = isAdmin(), tabs = admin ? adminTabs : studentTabs;
    const page = S.queue || S.feature === 'create' ? queueTab() : S.feature || S.tab;
    const active = tabs.some(([key]) => key === page) ? page : tabOf(page);
    if (!nav || navMode !== admin) {
      navMode = admin;
      nav = el('div', {class: 'make-navigation'},
        el('nav', {class: 'bottom-nav', 'aria-label': 'Основні розділи'},
          tabs.map(([key, label, name]) => el('button', {
            type: 'button', 'data-page': key, onclick: () => go(key),
          }, glyph(name), el('span', {}, label)))));
    }
    nav.querySelectorAll('[data-page]').forEach(node => {
      const selected = node.dataset.page === active;
      node.classList.toggle('active', selected);
      if (selected) node.setAttribute('aria-current', 'page');
      else node.removeAttribute('aria-current');
    });
    return nav;
  }
  function topbar(){
    const me=S.data.me;
    return el('header',{class:'mobile-top'},
      el('div',{class:'header-brand'},el('strong',{},me.name),
        small('Група '+(S.data.group||'ПІ-231')+(isAdmin()?', режим адміністратора':''))),
      el('button',{type:'button',class:'header-avatar','aria-label':'Профіль',onclick:()=>go('profile')},
        avatarFace('me',initials(me.name))));
  }
  const unique = values => [...new Set(values.filter(Boolean))];
  const lessonNames = lessons => unique(lessons.map(item=>item.subject)).join(' / ');
  const lessonRooms = lessons => unique(lessons.flatMap(item=>item.teachers_raw?.length
    ? item.teachers_raw.map(teacher=>teacher.room) : [item.room]));
  const cancelledLesson = name => /^(немає пари|нема пари|пари немає|скасовано|немає заняття)[.!]?$/iu.test((name||'').trim());
  const queueStates = {
    open: ['Запис відкрито', 'success'], paused: ['Призупинено', 'warning'],
    closed: ['Запис закрито', 'neutral'], archived: ['В архіві', 'neutral'],
  };
  const queueStatus = q => badge(...(queueStates[q.status] || queueStates.closed));
  const kindOf = q => consultation(q) ? 'Консультація' : q.type === 'coursework' ? 'Курсова робота' : 'Звичайна пара';
  const occupancy = q => q.capacity ? 'Зайнято '+q.count+' з '+q.capacity : 'У черзі: '+q.count;
  const aheadText = ahead => ahead == null ? null : ahead ? 'Перед вами: '+ahead : 'Ви наступні';
  // Лінія черги: одна поділка — одна людина попереду.
  function queueLine(ahead) {
    if (ahead == null) return null;
    const shown = Math.min(ahead, 9);
    return el('div', {class: 'queue-line', 'aria-hidden': 'true'},
      Array.from({length: shown}, () => el('i')), ahead > shown ? el('span', {}, '+' + (ahead - shown)) : null,
      el('b', {}, 'Ви'));
  }
  function placeBlock({position, ahead, title, note, turn}, ...extra) {
    return [
      el('div', {class: 'hero-place'},
        el('span', {class: 'hero-number'}, el('small', {}, '№'), position),
        el('span', {class: 'hero-info'}, small('Ваше місце'), el('strong', {}, title || aheadText(ahead) || 'Місце збережено'),
          note ? small(note) : null)),
      turn ? null : queueLine(ahead), ...extra];
  }
  // Стан учасника на парі важливіший за номер: саме його показуємо великим.
  const turnText = q => ({called: 'Ваша черга', serving: 'Ви здаєте'})[q.lesson?.own?.state];
  const people = count => ({one: 'особа', few: 'особи'})[new Intl.PluralRules('uk').select(count)] || 'осіб';
  function queueRow(q) {
    const own = !isAdmin() && q.my_position != null;
    const canJoin = !isAdmin() && !own && q.status === 'open' && !(q.capacity && q.count >= q.capacity);
    return el('div', {class: 'queue-row' + (own ? ' mine' : '')},
      btn([
        own ? el('span', {class: 'queue-mark'}, el('small', {}, 'Місце'), el('strong', {}, '№' + q.my_position))
          : el('span', {class: 'queue-mark'}, el('strong', {}, q.count), el('small', {}, people(q.count))),
        el('span', {class: 'queue-copy'}, el('strong', {}, q.subject),
          small([q.teacher, kindOf(q) === 'Звичайна пара' ? null : kindOf(q)].filter(Boolean).join(', ')),
          q.pair_plan ? small(pairPlanText(q)) : null,
          q.status === 'open' ? null : queueStatus(q)),
      ], () => openQueue(q.id), 'queue-open'),
      canJoin ? el('button', {type: 'button', class: 'btn', 'aria-label': 'Стати в чергу: ' + q.subject, onclick: () => quickJoin(q.id)}, 'Стати')
        : glyph('chevron-right'));
  }
  async function quickJoin(id) {
    if (S.busy || S.loading) return;
    try { joinWizard(await api('/queues/' + id)); }
    catch (error) { toast(error.message, true); }
  }
  function queueSection(title, queues) {
    return el('section', {class: 'queue-section'}, el('h2', {}, title),
      el('div', {class: 'queue-list'}, queues.map(queueRow)));
  }
  function queuesPage() {
    const list = el('div', {class: 'queue-sections'});
    const search = el('input', {type: 'search', placeholder: 'Предмет або викладач',
      value: S.search || '', 'aria-label': 'Знайти предмет або викладача'});
    const update = () => {
      S.search = search.value;
      const queues = H.filteredQueues();
      const own = queues.filter(q => q.my_position != null);
      const available = queues.filter(q => q.my_position == null);
      list.replaceChildren(
        ...(own.length ? [queueSection('Мої записи', own)] : []),
        ...(available.length ? [queueSection('Доступні черги', available)] : []),
        ...(!queues.length ? [el('p', {class: 'queue-empty'},
          S.data.queues.length ? 'Черг за цими умовами немає.' : 'Відкритих черг поки немає.')] : []));
    };
    search.addEventListener('input', update);
    update();
    const names = [...new Set(S.data.queues.map(q => q.subject))].sort((a, b) => a.localeCompare(b, 'uk'));
    if (!names.includes(S.subjectFilter)) S.subjectFilter = '';
    const chips = names.length > 1 ? el('div', {class: 'chips', role: 'group', 'aria-label': 'Предмет'},
      ['', ...names].map(name => el('button', {type: 'button', 'aria-pressed': String(S.subjectFilter === name), onclick: event => {
        S.subjectFilter = name;
        chips.querySelectorAll('button').forEach(node => node.setAttribute('aria-pressed', String(node === event?.currentTarget)));
        update();
      }}, name || 'Усі предмети'))) : null;
    const filters = el('select', {'aria-label': 'Тип черги'},
      H.queueTypes.map(([key, label]) => el('option', {value: key, selected: S.queueTypeFilter === key}, label)));
    filters.addEventListener('change', () => { S.queueTypeFilter = filters.value; update(); });
    return el('main', {class: 'page make-queues'},
      heading('Черга'),
      el('div', {class: 'queue-toolbar'},
        el('label', {class: 'search'}, glyph('search'), search),
        filters),
      chips, list,
      button('Історія моїх записів', () => openFeature('history'), 'secondary', 'clock-history'));
  }
  function appearance(){
    if(S.busy)return;
    const prefs=H.appearanceSettings();
    const panel=sheet('Оформлення','');panel.classList.add('appearance-modal');
    const body=el('div',{class:'modal-body'}), themeOptions=el('div',{class:'theme-options'}), colors=el('div',{class:'accent-options'});
    const refresh=()=>{
      const p=H.appearanceSettings();
      themeOptions.querySelectorAll('button').forEach(n=>{n.classList.toggle('selected',n.dataset.theme===p.theme);n.setAttribute('aria-pressed',String(n.dataset.theme===p.theme));});
      colors.querySelectorAll('button').forEach(n=>{n.classList.toggle('selected',n.dataset.accent===p.accent);n.setAttribute('aria-pressed',String(n.dataset.accent===p.accent));});
    };
    [['light','Світла'],['dark','Темна'],['system','Системна']].forEach(([key,label])=>themeOptions.append(el('button',{type:'button','data-theme':key,'aria-label':label+' тема',onclick:()=>{H.setAppearance({theme:key});refresh();}},el('span',{class:'theme-preview '+key},el('i'),el('i'),el('i')),el('strong',{},label),glyph('check-circle-fill'))));
    [['green','Зелений'],['blue','Синій'],['violet','Фіолетовий'],['teal','Бірюзовий'],['pink','Рожевий'],['orange','Помаранчевий']].forEach(([key,label])=>colors.append(el('button',{type:'button','data-accent':key,'aria-label':label+' акцент',onclick:()=>{H.setAppearance({accent:key});refresh();}},el('i',{class:'swatch swatch-'+key},glyph('check-lg')),el('span',{},label))));
    body.append(el('section',{class:'appearance-section'},el('h3',{},'Тема'),themeOptions),el('section',{class:'appearance-section'},el('h3',{},'Акцентний колір'),colors),
      el('label',{class:'switch-row'},el('span',{},el('strong',{},'Зменшений рух'),el('small',{},'Мінімум анімацій і переходів')),el('input',{type:'checkbox',checked:prefs.reduced,onchange:event=>H.setAppearance({reduced:event.target.checked})})));
    panel.append(body,el('div',{class:'modal-actions'},el('span',{class:'saved-hint'},glyph('cloud-check'),' Зберігається автоматично'),button('Готово',closeSheet)));refresh();
  }
  function preferences(){
    const panel=sheet('Сповіщення й приватність','Виклик до здачі, запити на обмін і заміни в розкладі приходять завжди.');
    const toggle=(key,title,description)=>{
      const control=el('input',{type:'checkbox',checked:S.data.me.settings[key],onchange:async()=>{
        control.disabled=true;
        try{
          const saved=await api('/settings',{[key]:control.checked});
          S.data.me.settings=saved.settings;toast(saved.message);
        }catch(error){toast(error.message,true);}
        control.checked=S.data.me.settings[key];control.disabled=false;
      }});
      return el('label',{class:'switch-row'},el('span',{},el('strong',{},title),el('small',{},description)),control);
    };
    panel.append(el('div',{class:'preferences'},
      toggle('notify_labs','Нагадування про борги','Щонеділі о 18:00 — які роботи ще не здано'),
      toggle('notify_schedule','Розклад на завтра','Щовечора о 17:00 і нагадування про останні пари'),
      toggle('notify_swaps','Підказки про обмін','Коли хтось поруч хоче помінятися місцями'),
      toggle('share_journal','Показувати мої оцінки групі','Староста й адміністратори бачать їх у журналі групи та можуть виправляти. Примітки завжди приватні.')),
      el('div',{class:'modal-actions'},button('Готово',closeSheet)));
  }
  function waitCard(queue){
    const estimate=queue.wait;
    if(!estimate){
      return queue.lesson?.collecting ? card('wait-card',
        el('h2',{},glyph('clock-history'),'Орієнтовне очікування'),
        el('p',{},'Очікуємо підтвердження готовності учасників.')) : null;
    }
    const minutes=estimate.minutes;
    const duration=minutes==null?'Час невідомий':minutes===0?'Нікого попереду':'≈ '+minutes.toLocaleString('uk-UA')+' хв';
    return card('wait-card',
      el('h2',{},glyph('clock-history'),estimate.live?'Орієнтовне очікування':'Оцінка за планом черги'),
      el('strong',{class:'wait-value'},duration),
      estimate.people_ahead?el('p',{class:'wait-ahead'},'Попереду: '+estimate.people_ahead):null,
      minutes==null?small('Не всі учасники вказали час здачі.'):minutes>0
        ?small(estimate.live?'Сума запланованого часу учасників попереду.':'Сума запланованого часу. Виклик ще не почався.'):null);
  }
  function adminPage() {
    const queues = S.data.queues;
    return el('main', {class: 'page make-admin'},
      heading('Черга', button('Створити', () => openFeature('create'), 'primary', 'plus-lg')),
      queues.length ? queueSection('Поточні черги', queues) : el('p', {class: 'queue-empty'}, 'Поточних черг поки немає.'),
      button('Сесії та історія', () => go('admin-history'), 'secondary', 'clock-history'));
  }
  function queuePage(q,own,entries,controls,dock,otherActions){
    const ahead=q.lesson?.people_ahead ?? q.wait?.people_ahead, turn=own&&turnText(q);
    const state=own&&(q.lesson?.states?.[String(own.id)]||(q.status==='paused'?'Черга на паузі':'Очікує'));
    const labs=own?labText(own):'';
    const place=own?el('section',{class:'hero your-place'+(turn?' turn':''),'aria-label':'Ваше місце в черзі'},
      placeBlock({position:own.position,ahead,title:turn,note:state,turn},labs?small(labs):null)):null;
    const actions=own&&otherActions.children.length?card('queue-actions',el('h2',{},'Дії із записом'),otherActions):null;
    const notes={paused:'Чергу призупинено. Місця збережено, виклики продовжаться після відновлення.',
      closed:'Запис закрито. Черга для записаних триває.',archived:'Архівна черга доступна лише для перегляду.'};
    return el('main',{class:'page queue-detail'},heading(q.subject,null,H.goBack),
      el('section',{class:'queue-facts'},el('p',{},q.teacher),
        el('div',{class:'queue-about'},queueStatus(q),badge(kindOf(q)),badge(occupancy(q))),
        q.description?el('p',{class:'queue-description'},q.description):null,
        q.pair_plan?small(pairPlanText(q)):null),
      notes[q.status]?el('p',{class:'notice'},notes[q.status]):null,
      place,
      isAdmin()||own?null:waitCard(q),
      dock.children.length?dock:null,controls,actions,
      el('section',{},el('div',{class:'section-heading'},el('h2',{},'Учасники'),small(q.count)),
        q.lesson?el('p',{class:'muted list-note'},'Номери — збережені місця. Викликають згори вниз серед присутніх.'):null,
        el('div',{class:'card entry-list'},entries.length?entries:el('div',{class:'empty-state'},glyph('people'),el('h3',{},'У черзі поки нікого'),
          q.status==='open'?el('p',{},'Перше місце вільне.'):null))));
  }
  function profilePage(){
    const name=S.data.me.name;
    const row=(icon,title,description,action)=>btn([el('span',{class:'subject-icon'},glyph(icon)),el('div',{},el('strong',{},title),description?small(description):null),glyph('chevron-right')],action,'');
    const group=(title,...items)=>el('section',{},el('h2',{},title),el('div',{class:'card settings-list'},items.filter(Boolean)));
    return el('main',{class:'page make-profile'},heading('Профіль'),
      card('profile-card',el('div',{class:'profile-avatar'},avatarFace('me',initials(name))),
        el('div',{},el('h2',{},name),el('p',{class:'muted'},'Група '+(S.data.group||'ПІ-231')),
          S.data.me.admin_title?el('p',{},S.data.me.admin_title):null,
          isAdmin()?badge('Режим адміністратора','accent'):null)),
      group('Навчання',
        row('people','Моя група','Склад і підгрупи',()=>go('group')),
        row('code-slash','Мої лабораторні','Що здано і що лишилося',()=>go('labs')),
        row('arrow-left-right','Обміни місцями',S.data.swaps.length?'Нових запитів: '+S.data.swaps.length:null,()=>go('swaps')),
        row('clock-history','Історія черг',null,()=>openFeature('history')),
        row('journal-bookmark','Мої пропозиції','Предмети та викладачі',()=>openFeature('proposals'))),
      group('Налаштування',
        row('palette','Оформлення','Тема, колір і рух',appearance),
        row('bell','Сповіщення й приватність','Що надсилати й хто бачить оцінки',preferences),
        S.data.me.is_admin?row('shield-check',isAdmin()?'Режим студента':'Режим адміністратора',
          isAdmin()?'Повернутися до власних записів':'Керування чергами й групою',switchMode):null),
      group('Підтримка',row('question-circle','Допомога',null,()=>go('help')),
        row('chat-left-text','Звернення та відповіді','Повідомити про проблему',()=>openFeature('bugs'))),
      !H.initData?button('Вийти з профілю',H.logout,'ghost','box-arrow-right'):null,
      S.data.version?el('p',{class:'version'},'Версія '+S.data.version):null);
  }
  function accessPage(...content){
    return el('main',{class:'app-access'},
      card('access-card',
        small('Навчальна група'),
        el('h1',{},'ПІ‑231'),
        el('p',{},'Черги на здачу робіт, розклад, заміни та оцінки.'),
        ...content));
  }
  function loginPage(){
    const session=H.browserSession;
    const content=el('div',{class:'access-actions login-card'});
    if(!session.ready)content.append(el('p',{role:'status'},'Перевіряємо профіль…'));
    else if(session.enabled){
      const query=new URLSearchParams(location.search);
      if(query.get('login')==='failed')content.append(el('p',{role:'alert',class:'notice'},H.loginFailureMessage(query.get('reason'))));
      content.append(el('a',{href:'/auth/telegram/start',class:'btn btn-primary full'},glyph('telegram'),'Увійти через Telegram'));
    }else content.append(el('p',{class:'notice'},'Вхід у браузері поки не налаштовано. Відкрийте мініапку в Telegram.'));
    content.append(small('У Telegram вхід відбувається автоматично.'));
    content.append(button('Встановити застосунок',async()=>toast(await window.PI231PWA?.install()||'Відкрийте меню браузера → «Встановити застосунок».'),'ghost','download'));
    return accessPage(content);
  }
  function decorate(page){
    page.classList.add('content','page');
    if(S.feature)page.dataset.feature=S.feature;
    return page;
  }
  function swapsPage(){
    const main=el('main',{class:'page make-swaps'},heading('Обміни місцями',null,H.goBack)),list=el('div',{class:'two-col'}),tabs=el('div',{class:'segment'});
    const choose=outgoing=>{
      tabs.querySelectorAll('button').forEach((n,i)=>n.classList.toggle('active',Boolean(i)===outgoing));
      const rows=outgoing?(S.data.outgoing_swaps||[]):S.data.swaps;
      list.replaceChildren(...(rows.length?rows.map(inv=>{
        const subject=S.data.queues.find(q=>q.id===inv.session_id)?.subject||'Черга';
        const timer=badge('10 хв','warning');
        if(inv.status==='pending')timer.dataset.expires=inv.expires_at;
        const actions=el('div',{class:'action-row'});
        if(!outgoing)actions.append(button('Прийняти',()=>H.mutate('/swaps/'+inv.token,{accept:true}),'primary','check-lg'));
        if(!outgoing&&inv.status==='pending')actions.append(button('Відхилити',()=>H.mutate('/swaps/'+inv.token,{accept:false}),'secondary','x-lg'));
        if(outgoing)actions.append(el('p',{class:'muted'},'Очікуємо відповідь іншого студента.'));
        return card('swap-card',el('div',{class:'swap-top'},timer,el('span',{class:'muted'},subject)),el('div',{class:'swap-people'},el('div',{},el('span',{class:'mini-avatar'},initials(inv.sender_name)),el('small',{},outgoing?'Ви':inv.sender_name),el('strong',{},inv.sender_position?'№'+inv.sender_position:'—')),glyph('arrow-left-right'),el('div',{},el('span',{class:'mini-avatar accent'},initials(inv.target_name)),el('small',{},outgoing?inv.target_name:'Ви'),el('strong',{},inv.target_position?'№'+inv.target_position:'—'))),actions);
      }):[card('empty-state',glyph('arrow-left-right'),el('h3',{},'Запитів поки немає'),el('p',{},'Запропонуйте обмін у картці черги.'))]));tick();
    };
    tabs.append(btn(['Вхідні ',el('span',{},S.data.swaps.length)],()=>choose(false),'active'),btn(['Вихідні ',el('span',{},S.data.outgoing_swaps?.length||0)],()=>choose(true),''));
    main.append(el('div',{class:'toolbar'},tabs),list);choose(false);return main;
  }
  function tick(){
    document.querySelectorAll('[data-expires]').forEach(node=>{
      const seconds=Math.max(0,Math.ceil((Date.parse(node.dataset.expires)-Date.now())/1000));
      node.textContent=seconds?String(Math.floor(seconds/60)).padStart(2,'0')+':'+String(seconds%60).padStart(2,'0'):'Час вичерпано';
      if(!seconds)node.closest('.swap-card')?.querySelectorAll('button').forEach(button=>button.disabled=true);
    });
  }
  function lessonCard(slot,date){
    const lessons=slot.lessons||[];
    const cancelled=lessons.length && lessons.every(item=>cancelledLesson(item.subject));
    const upcoming=S.data?.next_lesson;
    const active=upcoming?.ongoing && date===upcoming.date && (upcoming.number??upcoming.pair)===slot.number;
    const state=!lessons.length?' lesson-empty':cancelled?' lesson-cancelled':lessons.some(item=>item.is_replacement)?' lesson-changed':'';
    return el('article',{class:'lesson-row'+state},
      slot.exam_time?el('div',{class:'lesson-time'},el('b',{},slot.exam_time)):
      el('div',{class:'lesson-time'},el('strong',{},slot.number),
        slot.startTime&&slot.endTime?el('span',{},slot.startTime+'–'+slot.endTime):null),
      el('div',{class:'lesson-card'},lessons.length?lessons.map(l=>{
        const cancelled=cancelledLesson(l.subject);
        const details=l.teachers_raw?.length
          ? l.teachers_raw.map(t=>t.name+(t.room?' · ауд. '+t.room:'')).join(' / ')
          : [l.teacher,l.room&&'ауд. '+l.room].filter(Boolean).join(' · ');
        return el('div',{class:'real-lesson'},el('div',{class:'lesson-title'},el('h3',{},l.subject),
          cancelled?badge('Скасовано','danger'):l.is_replacement?badge('Заміна','warning'):null,
          active&&!cancelled?badge('Триває','success'):null),
          !cancelled&&details?el('p',{},details):null,l.note?el('p',{class:'lesson-note'},l.note):null);
      }):el('p',{},'Заняття немає')));
  }
  const ui={glyph,button,badge,card,heading,go,unique,lessonNames,lessonRooms,cancelledLesson,queueSection,queueStatus,placeBlock,turnText};
  const {homePage,labsPage,groupPage}=window.createPI231Home(H,ui);
  const {joinWizard}=window.createPI231Join(H,ui);
  const {helpPage}=window.createPI231Help(H,ui);
  return {navigation,topbar,homePage,labsPage,groupPage,queuesPage,profilePage,adminPage,queuePage,loginPage,accessPage,lessonCard,appearance,decorate,glyph,heading,card,badge,button,joinWizard,helpPage,swapsPage,tick};
};
