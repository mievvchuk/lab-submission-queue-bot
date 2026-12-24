"use strict";
/* Електронний журнал: особисті оцінки й журнал групи. Спільні форми й стан — із features.js. */
window.createPI231Journal = function ({H, S, accessError, api, badge, btn, card, closeSheet, current, el, field, form, input, list, open, rows, select, send, sheet, small, currentState, text, toast, updateBusy}) {
  // features.js замінює об’єкт стану при кожному відкритті розділу — читаємо актуальний.
  const compactJournal = () => Boolean(window.matchMedia?.('(max-width: 700px)').matches);
  const gradeValue = value => value == null ? 'Не внесено' : String(value);
  const gradeSummary = value => value == null ? '—' : Number(value).toLocaleString('uk-UA',{maximumFractionDigits:2});
  const attestationSummary = stats => gradeSummary(
    stats?.actual ?? stats?.attestation_grade ?? (stats?.average == null ? null : Math.round(stats.average)),
  );
  // Фактичні результати зберігаються поруч з оцінками робіт, але не входять до середніх балів.
  const isResult = item => ['semester','exam','credit'].includes(item.kind)||(item.kind==='attestation'&&item.number<=2);
  const gradeText = (kind,value) => kind==='credit'&&value!=null?(value?'Зараховано':'Не зараховано'):gradeSummary(value);
  const journalDueDate = value => value ? value.split('-').reverse().join('.') : '';
  function gradeEditor(description, record, save, remove, ownRecord) {
    if(S.busy)return;
    const grade=input({type:'text',inputmode:'decimal',autocomplete:'off',value:record?.grade??'', 'aria-label':'Оцінка від 0 до 5'});
    const note=input({required:false,maxlength:500,value:record?.note||'',placeholder:'За бажанням'});
    const rawGrade=()=>String(grade.value).trim().replace(',','.');
    const syncShortcuts=()=>{
      const raw=rawGrade();
      shortcuts.forEach((button,value)=>button.setAttribute('aria-pressed',String(raw!==''&&Number(raw)===value)));
    };
    const shortcuts=[0,1,2,3,4,5].map(value=>btn(String(value),()=>{
      grade.value=String(value);syncShortcuts();
    },'grade-shortcut'));
    grade.addEventListener('input',syncShortcuts);
    syncShortcuts();
    const editor=form([field('Оцінка від 0 до 5',grade),
      el('div',{class:'grade-shortcuts',role:'group','aria-label':'Швидкий вибір оцінки'},shortcuts),
      ownRecord?field('Примітка',note):null].filter(Boolean),'Зберегти',ctx=>{
      const raw=rawGrade(), value=Number(raw);
      if(!/^(?:\d+(?:\.\d+)?|\.\d+)$/.test(raw)||!Number.isFinite(value)||value>5)throw new Error('Введіть оцінку від 0 до 5.');
      return save(value,note.value.trim(),ctx);
    });
    const fields=[...editor.children], submit=fields.pop();
    editor.replaceChildren(...fields,el('div',{class:'grade-actions'},
      btn('Скасувати',()=>{if(!S.busy)closeSheet();},'button secondary'),submit),
      ...(record?[btn('Видалити оцінку',remove,'text-button danger')]:[]));
    const panel=sheet(record?'Редагувати оцінку':'Внести оцінку',description);
    panel.classList.add('grade-dialog');
    panel.append(editor);
  }
  function confirmGradeDeletion(record, reload) {
    if(S.busy)return;
    const panel=sheet('Видалити оцінку?',record.subject_name+' · '+(record.kind==='credit'?gradeText('credit',record.grade):gradeValue(record.grade)));
    const confirmation=form([], 'Так, видалити', async ctx=>{
      await api('/journal',{action:'delete',user_id:record.user_id,record_id:record.id,revision:record.revision});
      await reload(ctx,'Оцінку видалено');
    });
    confirmation.append(btn('Скасувати',()=>{if(!S.busy)closeSheet();},'button secondary'));
    panel.append(confirmation);
  }
  function journalTabs(choices, active, selectTab, label) {
    return el('div',{class:'journal-tabs',role:'group','aria-label':label},...choices.map(([value,text])=>
      el('button',{type:'button','aria-pressed':String(value===active),onclick:()=>{if(!S.busy)selectTab(value);}},text)));
  }
  function personalJournalPage(data) {
    const allSubjects=rows(data.subjects), viewer=data.viewer_id;
    const linkedCoursework=(course,subject)=>course.coursework_for===subject.key;
    const subjects=allSubjects.filter(s=>!s.coursework_for||!allSubjects.some(parent=>linkedCoursework(s,parent)));
    const params=new URLSearchParams(currentState().query||'');
    let selected=subjects.some(s=>s.key===params.get('subject'))?params.get('subject'):'';
    let attestation=compactJournal()?1:null, blankOnly=false;
    let subjectQuery='';
    // Борги рахує сервер; для минулих семестрів цих даних немає.
    const progressOf=key=>S.data.labs?.period===data.period?S.data.labs.subjects.find(item=>item.key===key):null;
    const unfinished=key=>{const item=progressOf(key);return item?item.total-item.done:0;};
    let editorKey=null, decimal=false, draft='', invalid=false, change=null, lastSaved=null;
    const content=el('section',{class:'personal-journal','aria-label':'Мої оцінки'});
    const own=()=>rows(data.records).filter(r=>r.user_id===viewer);
    const recordsFor=key=>own().filter(r=>r.subject_key===key||allSubjects.some(s=>s.key===r.subject_key&&s.coursework_for===key));
    const period=select(rows(data.periods).map(p=>[p,p.replace(':',' · семестр ')]),data.period);
    const query=key=>'?period='+encodeURIComponent(data.period)+(key?'&subject='+encodeURIComponent(key):'');
    currentState().backToSubjects=()=>{
      if(!selected)return false;
      route('');
      return true;
    };
    const route=key=>{
      if(S.busy)return;
      resetEditor();blankOnly=false;
      selected=key;attestation=compactJournal()?1:null;currentState().query=query(key);
      if(typeof location!=='undefined'&&typeof history!=='undefined') {
        const url=new URL(location.href);url.searchParams.set('page','journal');url.searchParams.set('period',data.period);
        key?url.searchParams.set('subject',key):url.searchParams.delete('subject');
        history.pushState({},'',url);
      }
      draw();
      if(typeof window.scrollTo==='function')window.scrollTo(0,0);
    };
    period.addEventListener('change',()=>{
      if(S.busy){period.value=data.period;return;}
      if(typeof location!=='undefined'&&typeof history!=='undefined'){
        const url=new URL(location.href);url.searchParams.set('page','journal');url.searchParams.set('period',period.value);
        selected?url.searchParams.set('subject',selected):url.searchParams.delete('subject');history.pushState({},'',url);
      }
      open('journal',true,'?period='+encodeURIComponent(period.value)+(selected?'&subject='+encodeURIComponent(selected):''));
    });
    const works=subject=>{
      const result=[];
      const sources=[subject,...allSubjects.filter(s=>linkedCoursework(s,subject))];
      for(const source of sources)for(const lab of rows(source.labs))for(let part=1;part<=lab.parts;part++)result.push({subject_key:source.key,kind:'lab',number:lab.number,part,title:(source===subject?(lab.title||'Лабораторна '+lab.number):source.name)+(lab.parts>1?' · оцінка '+part:''),optional:lab.optional_last&&part===lab.parts,attestation:source.coursework_for?2:(lab.attestation||1)});
      if(!subject.coursework_for)result.push(...resultWorks(subject));
      for(const r of recordsFor(subject.key))if(!allSubjects.some(s=>s.key===r.subject_key&&s.coursework_for)&&!result.some(w=>w.subject_key===r.subject_key&&w.kind===r.kind&&w.number===r.number&&w.part===(r.part||1)))
        result.push({subject_key:r.subject_key,kind:r.kind,number:r.number,part:r.part||1,title:(r.kind==='lab'?'Лабораторна ':'Робота ')+r.number+' · попередній запис',legacy:true,attestation:0});
      return result;
    };
    const resultWorks=subject=>{
      const control=data.controls?.[subject.key];
      const recorded=kind=>recordsFor(subject.key).some(r=>r.kind===kind);
      const controls=[['exam','Екзамен'],['credit','Залік']].filter(([kind])=>!control||control===kind||recorded(kind));
      return [['attestation','Атестація 1',1],['attestation','Атестація 2',2],['semester','Семестрова оцінка',1],...controls.map(([kind,title])=>[kind,title,1])]
        .map(([kind,title,number])=>({subject_key:subject.key,kind,number,part:1,title,attestation:'result'}));
    };
    const itemFor=(subject,work)=>recordsFor(subject.key).find(r=>r.subject_key===work.subject_key&&r.kind===work.kind&&r.number===work.number&&(r.part||1)===work.part);
    async function reload(ctx,message) {
      const fresh=await api('/journal'+query(selected));
      if(!current(ctx.token,ctx.epoch,ctx.key))return;
      Object.assign(data,fresh);resetEditor();closeSheet();draw();toast(message);
    }
    const workKey=work=>JSON.stringify([work.subject_key,work.kind,work.number,work.part]);
    const editFor=(work,record,grade)=>({
      action:'submit',period:data.period,user_id:viewer,subject_key:work.subject_key,
      kind:work.kind,number:work.number,part:work.part,grade,note:record?.note||'',
      ...(record?{record_id:record.id,revision:record.revision}:{})
    });
    const deleteFor=record=>({action:'delete',user_id:viewer,record_id:record.id,revision:record.revision});
    function resetEditor() {
      editorKey=null; decimal=false; draft=''; invalid=false; change=null; lastSaved=null;
    }
    function closeEditor() {
      if(S.busy)return;
      const key=editorKey;
      resetEditor();
      draw(key);
    }
    async function applyChange(operation) {
      if(S.busy||(change?.written&&operation!==change))return;
      const ctx={key:S.feature,token:currentState().token,epoch:S.epoch};
      const subject=subjects.find(s=>s.key===selected);
      const key=workKey(operation.work);
      change=operation; operation.error=false; lastSaved=null;
      S.busy=true; updateBusy(); draw();
      try {
        if(!operation.written) {
          await api('/journal',operation.body);
          operation.written=true;
        }
        if(!current(ctx.token,ctx.epoch,ctx.key))return;
        const fresh=await api('/journal'+query(subject.key));
        if(!current(ctx.token,ctx.epoch,ctx.key))return;
        Object.assign(data,fresh);
        const saved=itemFor(subject,operation.work);
        // A newer value from another session isn't this operation's undo target.
        const previous=operation.previous;
        const canUndo=saved?.can_edit!==false&&saved?.grade===operation.body.grade&&
          (!previous||(saved?.id===previous.id&&saved?.revision===previous.revision+1));
        resetEditor();
        lastSaved={
          work:operation.work,
          message:operation.undo?'Попереднє значення відновлено.':'Оцінку збережено.',
          ...(canUndo&&!operation.undo?{saved,previous}:{}),
        };
      } catch(err) {
        if(!accessError(err,ctx)&&current(ctx.token,ctx.epoch,ctx.key))operation.error=true;
      } finally {
        S.busy=false; updateBusy();
        if(current(ctx.token,ctx.epoch,ctx.key)&&!S.fatal)draw(key);
      }
    }
    function saveGrade(work,record,grade) {
      if(record&&grade===record.grade){closeEditor();return;}
      return applyChange({work,previous:record,body:editFor(work,record,grade)});
    }
    function undoGrade() {
      const action=lastSaved;
      if(!action?.saved||S.busy)return;
      const {work,saved,previous}=action;
      const body=previous?editFor(work,{...saved,note:previous.note},previous.grade):deleteFor(saved);
      return applyChange({work,undo:true,body});
    }
    function picker(work,record) {
      const credit=work.kind==='credit';
      const controls=[el('div',{class:'personal-grade-options'+(credit?' credit-options':''),role:'group','aria-label':'Бал для '+work.title},
        ...(credit?[1,0]:[0,1,2,3,4,5]).map(n=>el('button',{type:'button',class:'personal-grade-option',
          'aria-pressed':String(record?.grade===n),onclick:()=>saveGrade(work,record,n)},credit?gradeText('credit',n):String(n))))];
      if(decimal) {
        const value=input({type:'text',inputmode:'decimal',autocomplete:'off',value:draft,
          'aria-label':'Дробова оцінка від 0 до 5','aria-invalid':String(invalid)});
        value.addEventListener('input',()=>{draft=value.value;invalid=false;value.setAttribute('aria-invalid','false');});
        const decimalForm=el('form',{class:'personal-grade-decimal',novalidate:true},value,
          el('button',{type:'submit',class:'button secondary'},'Записати бал'));
        decimalForm.addEventListener('submit',event=>{
          event.preventDefault();
          draft=String(value.value);
          const raw=draft.trim().replace(',','.'),grade=Number(raw);
          if(!/^(?:\d+(?:\.\d+)?|\.\d+)$/.test(raw)||!Number.isFinite(grade)||grade>5) {
            invalid=true;draw(workKey(work),'decimal');return;
          }
          return saveGrade(work,record,grade);
        });
        if(invalid)decimalForm.append(el('small',{class:'personal-grade-error',role:'alert'},'Введіть бал від 0 до 5, наприклад 4,5.'));
        controls.push(decimalForm);
      }
      controls.push(el('div',{class:'personal-picker-actions'},
        isResult(work)?null:btn(decimal?'Приховати поле':'Дробова',()=>{
          decimal=!decimal;invalid=false;draw(workKey(work),decimal?'decimal':'toggle');
        },'text-button personal-decimal-toggle'),
        record?btn('Видалити оцінку',()=>confirmGradeDeletion(record,reload),'text-button danger'):null,
        btn('Закрити',closeEditor,'text-button')));
      return el('div',{class:'personal-grade-picker',onkeydown:event=>{
        if(event.key==='Escape'){event.stopPropagation();closeEditor();}
      }},...controls);
    }
    function workCard(subject,work,status) {
      const record=itemFor(subject,work),key=workKey(work);
      const expanded=key===editorKey;
      const value=el('span',{class:record?'personal-grade':'personal-missing'},record?gradeText(work.kind,record.grade):'+');
      const editable=record?.can_edit!==false&&(!work.legacy||record);
      const label=(record?'Редагувати оцінку '+gradeText(work.kind,record.grade):'Внести оцінку')+' · '+work.title;
      const openEdit=()=>{
        if(S.busy||change?.written)return;
        if(expanded){closeEditor();return;}
        resetEditor();
        editorKey=key;
        draft=record?String(record.grade).replace('.',','):'';
        draw(key,'choice');
      };
      return el('article',{class:'personal-work','data-work':key,'data-expanded':String(expanded)},
        el('div',{class:'personal-work-heading'},el('h3',{},work.title),
          work.optional?small('За потреби'):!record&&work.kind==='lab'&&!work.legacy?small(
            progressOf(work.subject_key)?.works.find(item=>item.number===work.number)?.status==='passed'?'Здано, оцінки немає':'Не здано'):null,record?.note?el('p',{class:'work-note'},record.note):null),
        editable?el('button',{type:'button',class:'personal-grade-button','aria-label':label,
          'aria-expanded':String(expanded),'data-filled':String(Boolean(record)),disabled:S.busy,onclick:openEdit},value)
          :el('span',{class:'personal-grade-button'},record?value:el('span',{class:'personal-missing'},'—')),
        status,
        expanded&&!S.busy&&!change?.written?picker(work,record):null);
    }
    function changeStatus() {
      if(change) {
        if(!change.error)return el('div',{class:'personal-journal-status',role:'status'},'Зберігається…');
        return el('div',{class:'personal-journal-status personal-grade-error'},
          el('span',{role:'alert'},change.written?'Бал записано, але журнал не оновився.':'Не вдалося зберегти оцінку.'),
          btn('Повторити',()=>applyChange(change),'text-button'),
          !change.written?btn('Закрити',closeEditor,'text-button'):null);
      }
      if(lastSaved)return el('div',{class:'personal-journal-status'},
        el('span',{role:'status'},lastSaved.message),
        lastSaved.saved?btn('Скасувати дію',undoGrade,'text-button'):null);
      return null;
    }
    function draw(focusKey,target='trigger') {
      const subject=subjects.find(s=>s.key===selected);
      const toolbar=el('div',{class:'personal-journal-toolbar'},subject?btn('Усі предмети',()=>route(''),'button secondary'):null,(rows(data.periods).length>1?field('Навчальний період',period):small(data.period.replace(':',' · семестр '))),H.isAdmin()?btn('Журнал групи',()=>open('journal',false,'?period='+encodeURIComponent(data.period)+'&scope=group'),'button secondary'):null);
      if(!subject) {
        const subjectRows=subjects.map(s=>{
          const summary=data.averages?.[viewer]?.[s.key]?.all;
          const progress=summary?.total>0?summary.filled+' із '+summary.total+' оцінок':null;
          return el('li',{},el('button',{type:'button',class:'personal-subject-row',onclick:()=>route(s.key)},
            el('span',{class:'personal-subject-copy'},el('strong',{},s.name),progress?small(progress):null,unfinished(s.key)?badge('Не здано: '+unfinished(s.key)):null),
            el('strong',{class:'personal-subject-average','aria-label':'Середній бал: '+gradeSummary(summary?.average)},gradeSummary(summary?.average)),
            el('span',{class:'personal-subject-chevron','aria-hidden':'true'},'›')));
        });
        const nothing=el('p',{class:'notice',hidden:true},'За цим пошуком предметів немає.');
        const search=input({type:'search',required:false,placeholder:'Назва предмета','aria-label':'Пошук предмета',value:subjectQuery});
        const filter=()=>{
          subjectQuery=search.value;
          const needle=subjectQuery.trim().toLocaleLowerCase('uk');
          subjectRows.forEach((row,index)=>{row.hidden=!subjects[index].name.toLocaleLowerCase('uk').includes(needle);});
          nothing.hidden=!subjects.length||subjectRows.some(row=>!row.hidden);
        };
        search.addEventListener('input',filter);filter();
        content.replaceChildren(toolbar,...(subjects.length>3?[search]:[]),el('div',{class:'personal-subject-list-heading'},small('Предмет'),small('Середній за семестр')),
          el('ul',{class:'personal-subject-list'},...subjectRows),nothing);
        if(!subjects.length)content.append(el('p',{class:'notice'},'Предметів поки немає.'));
        return;
      }
      const summary=data.averages?.[viewer]?.[subject.key];
      const averages=subject.coursework_for?null:el('div',{class:'personal-averages'},...[1,2,'all'].map(n=>{
        const average=summary?.[String(n)];
        const due=rows(data.dates).find(d=>d.subject_key===subject.key&&d.number===n)?.due_date;
        return el('div',{},small(n==='all'?'Середній за семестр':'Атестація '+n),el('strong',{},n==='all'?gradeSummary(average?.average):attestationSummary(average)),average?.actual!=null?small('Виставлено'+(average.attestation_grade!=null?' · за роботами '+average.attestation_grade:'')):null,due?small('Дата: '+journalDueDate(due)):null);
      }));
      const subjectNav=el('nav',{class:'personal-subject-nav','aria-label':'Мої предмети'},...subjects.map(s=>el('button',{type:'button','aria-current':s.key===selected?'page':null,onclick:()=>route(s.key)},s.name)));
      const workList=works(subject);
      const tabs=[[1,'Атестація 1'],[2,'Атестація 2'],['result','Підсумки']];
      if(workList.some(w=>w.legacy))tabs.push([0,'Попередні']);
      if(!compactJournal())tabs.unshift([null,'Усі роботи']);
      const inTab=subject.coursework_for?workList:attestation===null?workList.filter(w=>!isResult(w)):workList.filter(w=>w.attestation===attestation);
      const visible=blankOnly?inTab.filter(w=>!itemFor(subject,w)):inTab;
      const status=changeStatus();
      const statusKey=(change||lastSaved)?.work;
      const statusInRow=Boolean(statusKey&&visible.some(w=>workKey(w)===workKey(statusKey)));
      content.replaceChildren(toolbar,el('div',{class:'personal-journal-layout'},subjectNav,el('div',{class:'personal-journal-detail'},
        el('h2',{},subject.name),averages,subject.coursework_for?null:journalTabs(tabs,attestation,value=>{resetEditor();attestation=value;draw();},'Роботи за атестацією'),
        attestation==='result'?small('Оцінки, які вам виставили фактично. На середній бал не впливають.'):null,
        el('div',{class:'personal-work-controls'},el('button',{type:'button',class:'personal-blank-filter',
          'aria-pressed':String(blankOnly),disabled:S.busy,onclick:event=>{
            if(S.busy)return;
            const focused=typeof document!=='undefined'&&document.activeElement===event?.currentTarget;
            resetEditor();blankOnly=!blankOnly;draw();
            if(focused)content.querySelector?.('.personal-blank-filter')?.focus?.();
          }},'Лише порожні')),
        el('div',{class:'personal-journal-feedback'},statusInRow?null:status),
        el('div',{class:'personal-work-list'},...visible.map(w=>workCard(subject,w,statusInRow&&workKey(w)===workKey(statusKey)?status:null))),
        !visible.length?el('p',{class:'notice'},blankOnly&&inTab.length?'Тут усі оцінки внесено.':'У цьому розділі немає робіт.'):null)));
      if(focusKey) {
        const row=[...content.querySelectorAll('[data-work]')].find(n=>n.getAttribute('data-work')===focusKey);
        const selector={trigger:'.personal-grade-button',choice:'.personal-grade-option[aria-pressed="true"], .personal-grade-option',decimal:'input',toggle:'.personal-decimal-toggle'}[target];
        const focus=target==='choice'?row?.querySelector?.('.personal-grade-option[aria-pressed="true"]')||row?.querySelector?.('.personal-grade-option'):row?.querySelector?.(selector);
        if(focus)focus.focus?.(target==='decimal'?undefined:{preventScroll:true});
        else if(change?.error||lastSaved?.saved)content.querySelector?.('.personal-journal-status button')?.focus?.({preventScroll:true});
      }
    }
    draw();return [content];
  }

  let journalSubject='', journalStudent=null, journalPresentation=null, journalAttestation=1;
  function journalPage(data) {
    if(!data.group)return personalJournalPage(data);
    const query = (review=data.group,period=data.period) => '?period='+encodeURIComponent(period)+(review?'&scope=group':'');
    const save = async (values, ctx) => {
      await send('/journal', values, ctx, false);
      if(current(ctx.token,ctx.epoch,ctx.key))await open('journal',true,query());
    };
    const period=select(rows(data.periods).map(p=>[p,p.replace(':',' · семестр ')]),data.period);
    period.addEventListener('change',()=>open('journal',false,query(data.group,period.value)));
    const subjects=rows(data.subjects);
    const requested=new URLSearchParams(currentState().query||'').get('subject');
    const initial=subjects.some(s=>s.key===requested)?requested:subjects.some(s=>s.key===journalSubject)?journalSubject:subjects[0]?.key||'';
    const subjectFilter={value:initial};
    const pick=key=>{
      subjectFilter.value=journalSubject=key;
      const params=new URLSearchParams(currentState().query||'');params.set('subject',key);params.set('scope','group');currentState().query='?'+params.toString();
      if(typeof location!=='undefined'&&typeof history!=='undefined'){
        const url=new URL(location.href);url.searchParams.set('page','journal');url.searchParams.set('subject',key);url.searchParams.set('period',data.period);history.replaceState({},'',url);
      }
      draw();
    };
    const subjectSelect=select(subjects.map(s=>[s.key,s.name]),initial);
    subjectSelect.setAttribute('aria-label','Предмет журналу групи');
    subjectSelect.addEventListener('change',()=>pick(subjectSelect.value));
    const search=input({type:'search',required:false,placeholder:'Прізвище або ім’я','aria-label':'Пошук студента'});
    let presentation=journalPresentation||(compactJournal()?'cards':'table');
    const viewSwitch=el('div',{class:'journal-view-switch'});
    const tables=el('div',{class:'journal-tables'});
    const tone = value => value===undefined||value===''?'':Number(value)===5?' grade-five':Number(value)<3?' grade-low':'';
    const grade = value => el('span',{class:'journal-grade'+tone(value),'aria-label':'Оцінка '+value+' із 5'},String(value));
    const gradePayload=(student,subject,column,record,grade,note)=>({
      action:'submit',period:data.period,user_id:student.id,subject_key:subject.key,
      kind:column.kind,number:column.number,part:column.part,grade,note,
      ...(record?{record_id:record.id,revision:record.revision}:{}),
    });
    async function reload(ctx,message) {
      const fresh=await api('/journal'+query());
      if(!current(ctx.token,ctx.epoch,ctx.key))return;
      Object.assign(data,fresh);closeSheet();draw();toast(message);
    }
    // Desktop grades are saved on change so the arrow-key workflow stays intact.
    const saveInline=async(student,subject,column,record,box)=>{
      const raw=box.value.trim().replace(',','.');
      const restore=()=>{box.value=record?.grade??'';};
      if(raw===''){
        restore();
        if(record)confirmGradeDeletion(record,reload);
        return;
      }
      if(record&&Number(raw)===Number(record.grade))return restore();
      const value=Number(raw);
      if(!Number.isFinite(value)||value<0||value>5){restore();return toast('Оцінка має бути від 0 до 5.',true);}
      box.disabled=true;
      try{
        await api('/journal',gradePayload(student,subject,column,record,value,record?.note||''));
        const fresh=await api('/journal'+query());
        if(!tables.isConnected)return;
        const focused=document.activeElement?.dataset?.cell;
        Object.assign(data,fresh);draw();
        if(focused)tables.querySelector('[data-cell="'+focused+'"]')?.focus();
      }catch(err){restore();toast(err.message,true);}
      finally{box.disabled=false;}
    };
    // Spreadsheet-style keys: arrows jump between grade cells, Enter saves.
    const moveFocus=e=>{
      const box=e.target;
      if(e.key==='Enter'){e.preventDefault?.();return box.blur();}
      const atStart=box.selectionStart===0&&box.selectionEnd===0, atEnd=box.selectionStart===box.value.length;
      const whole=box.selectionStart===0&&box.selectionEnd===box.value.length;
      const cell=box.closest('td'), row=cell?.parentElement;
      if(!row)return;
      const inputOf=td=>td?.querySelector('.journal-input');
      let next=null;
      if(e.key==='ArrowLeft'&&(atStart||whole)){for(let td=cell.previousElementSibling;td&&!next;td=td.previousElementSibling)next=inputOf(td);}
      else if(e.key==='ArrowRight'&&(atEnd||whole)){for(let td=cell.nextElementSibling;td&&!next;td=td.nextElementSibling)next=inputOf(td);}
      else if(e.key==='ArrowUp'||e.key==='ArrowDown'){
        const step=e.key==='ArrowUp'?'previousElementSibling':'nextElementSibling';
        for(let tr=row[step];tr&&!next;tr=tr[step])next=inputOf(tr.children[cell.cellIndex]);
      }else return;
      if(!next)return;
      e.preventDefault?.();next.focus();
    };
    const groupsFor=subject=>{
      const labs=rows(subject.labs).length?subject.labs:[{number:1,parts:1}];
      const groups=labs.map(l=>({kind:'lab',number:l.number,parts:l.parts,title:l.title||'ЛР '+l.number,optional_last:l.optional_last,attestation:l.attestation}));
      if(subject.coursework_for)return groups;
      for(const record of rows(data.records).filter(r=>r.subject_key===subject.key&&r.kind==='lab')){
        let group=groups.find(g=>g.number===record.number);
        if(!group){group={kind:'lab',number:record.number,parts:record.part||1,title:'ЛР '+record.number+' (раніше)',legacy:true};groups.push(group);}
        group.parts=Math.max(group.parts,record.part||1);
      }
      groups.sort((a,b)=>a.number-b.number);
      // An attestation is the average of its works: works of the 1st, «Атестація 1», the rest, «Атестація 2».
      const average=number=>({kind:'average',number,parts:1,title:number==='all'?'Семестр':'Атестація '+number});
      const first=groups.filter(g=>g.attestation===1);
      return [...first,average(1),...groups.filter(g=>g.attestation!==1),average(2),average('all')];
    };
    const cardJournal=(subject,students)=>{
      if(!students.length)return el('p',{class:'notice'},'Студентів за цим пошуком немає.');
      const student=students.find(s=>String(s.id)===String(journalStudent))||students[0];
      const chooser=select(students.map(s=>[s.id,s.name]),student.id);
      chooser.setAttribute('aria-label','Студент журналу групи');
      chooser.addEventListener('change',()=>{journalStudent=chooser.value;draw();});
      const records=rows(data.records).filter(r=>r.user_id===student.id&&r.subject_key===subject.key&&!isResult(r));
      const labs=rows(subject.labs);
      const configured=labs.flatMap(lab=>Array.from({length:lab.parts},(_,i)=>({...lab,kind:'lab',part:i+1})));
      const older=records.filter(r=>!configured.some(w=>w.kind===r.kind&&w.number===r.number&&w.part===(r.part||1)));
      const tabs=[[1,'Атестація 1'],[2,'Атестація 2']];
      if(older.length)tabs.push([0,'Попередні']);
      if(!tabs.some(([value])=>value===journalAttestation))journalAttestation=1;
      const columns=subject.coursework_for?configured:journalAttestation
        ? configured.filter(l=>(l.attestation||1)===journalAttestation)
        : older.map(r=>({kind:r.kind,number:r.number,part:r.part||1,title:(r.kind==='lab'?'ЛР ':'Атестація ')+r.number,parts:r.part||1}));
      const summary=data.averages?.[student.id]?.[subject.key]?.[journalAttestation];
      const due=rows(data.dates).find(d=>d.subject_key===subject.key&&d.number===journalAttestation)?.due_date;
      const semester=data.averages?.[student.id]?.[subject.key]?.all?.average;
      const cards=columns.map(column=>{
        const record=records.find(r=>r.kind===column.kind&&r.number===column.number&&(r.part||1)===column.part);
        const title=(column.title||'ЛР '+column.number)+(column.parts>1?' · оцінка '+column.part:'');
        const openEdit=()=>gradeEditor(student.name+' · '+title,record,async (grade,note,ctx)=>{
            await api('/journal',gradePayload(student,subject,column,record,grade,note));
            await reload(ctx,'Оцінку збережено');
          },()=>confirmGradeDeletion(record,reload),student.id===data.viewer_id);
        return el('article',{class:'mobile-grade-row'},
          el('div',{},el('strong',{},title),column.optional_last&&column.part===column.parts?small('За потреби'):null),
          btn(gradeValue(record?.grade),openEdit,'button secondary mobile-grade-button'));
      });
      return el('section',{class:'mobile-group-journal','aria-label':'Оцінки студента'},
        field('Студент',chooser),
        subject.coursework_for?null:journalTabs(tabs,journalAttestation,value=>{journalAttestation=value;draw();},'Атестації'),
        !subject.coursework_for&&journalAttestation?el('div',{class:'mobile-journal-summary'},small('Атестаційний бал'),el('strong',{},attestationSummary(summary)),due?small('Дата: '+journalDueDate(due)):null,semester!=null?small('Семестр: '+Number(semester).toFixed(2)):null):null,
        el('div',{class:'mobile-grade-list'},...cards),
        cards.length?null:el('p',{class:'notice'},'У цьому розділі немає робіт.'));
    };
    const draw=()=>{
      const needle=search.value.trim().toLocaleLowerCase('uk-UA');
      const students=rows(data.students).filter(s=>!needle||s.name.toLocaleLowerCase('uk-UA').includes(needle));
      viewSwitch.replaceChildren(journalTabs([['cards','Картки'],['table','Таблиця']],presentation,value=>{
        presentation=journalPresentation=value;draw();
      },'Вигляд журналу'));
      const selectedSubject=subjects.find(s=>s.key===subjectFilter.value);
      dates.hidden=Boolean(selectedSubject?.coursework_for);
      if(presentation==='cards'){
        const subject=selectedSubject;
        tables.replaceChildren(subject?cardJournal(subject,students):el('p',{class:'notice'},'Предметів поки немає.'));
        subjectSelect.value=subjectFilter.value;
        return;
      }
      const sections=subjects.filter(s=>s.key===subjectFilter.value).map(subject=>{
        const groups=groupsFor(subject), columns=groups.flatMap(g=>Array.from({length:g.parts},(_,i)=>({...g,part:i+1})));
        const head=el('thead',{},el('tr',{},el('th',{rowspan:2,scope:'col',class:'journal-name'},'Прізвище та ім’я'),groups.map(g=>{
          const due=rows(data.dates).find(d=>d.subject_key===subject.key&&d.number===g.number&&g.kind==='average')?.due_date;
          return el('th',{colspan:g.parts,scope:'colgroup',class:g.kind==='average'?'journal-average':null},g.title,due?el('small',{},due):null);
        })),
          el('tr',{},columns.map(c=>el('th',{scope:'col',class:c.kind==='average'?'journal-average':null},c.optional_last&&c.part===3?'3*':c.kind==='average'?(c.number==='all'?'Сер. бал':'Бал'):String(c.part)))));
        const recordIndex=new Map(rows(data.records).filter(r=>r.subject_key===subject.key).map(r=>[[r.user_id,r.kind,r.number,r.part||1].join(':'),r]));
        const body=el('tbody',{},students.map(student=>el('tr',{class:student.id===data.viewer_id?'journal-own-row':''},el('th',{scope:'row',class:'journal-name'},student.name),columns.map(column=>{
          if(column.kind==='average'){const a=data.averages?.[student.id]?.[subject.key]?.[column.number];return el('td',{class:'journal-average'},column.number==='all'?gradeSummary(a?.average):attestationSummary(a));}
          const record=recordIndex.get([student.id,column.kind,column.number,column.part].join(':'));
          const configured=subject.labs?.find(l=>l.number===column.number)?.parts||1;
          const editable=record?record.can_edit:((student.id===data.viewer_id||data.group)&&!column.legacy&&column.part<=configured);
          const cls='journal-cell'+(record?'':' cell-empty');
          if(editable)return el('td',{},el('span',{class:cls},
            el('input',{class:'journal-input'+tone(record?.grade),'data-cell':[student.id,subject.key,column.kind,column.number,column.part].join(':'),type:'text',inputmode:'decimal',autocomplete:'off',maxlength:4,value:record?.grade??'','aria-label':(data.group?student.name+', ':'')+column.title+', оцінка '+column.part,
              onchange:e=>saveInline(student,subject,column,record,e.target),onfocus:e=>e.target.select?.(),onkeydown:moveFocus})));
          return el('td',{},el('span',{class:cls},record?grade(record.grade):el('span',{'aria-label':'Оцінки ще немає'},'—')));
        }))));
        return el('section',{class:'journal-subject'},el('h2',{},subject.name),
          small('Щоб видалити оцінку, очистіть клітинку й підтвердіть дію.'),
          el('div',{class:'journal-table-scroll',role:'region',tabindex:0,'aria-label':'Таблиця оцінок: '+subject.name},el('table',{class:'journal-table'},el('caption',{class:'screen-reader-only'},subject.name+' — журнал групи'),head,body)),
          groups.some(g=>g.optional_last)?small('* Третя оцінка за лабораторну — за потреби.'):null,
          !students.length?small('У списку немає студентів за цим пошуком.'):null);
      });
      tables.replaceChildren(...sections);
      subjectSelect.value=subjectFilter.value;
    };
    search.addEventListener('input',draw);
    const dates=card(el('h2',{},'Дати атестацій'),!rows(data.dates).some(d=>d.due_date)?small('Дати ще не вказані. Власник додасть їх пізніше.'):small('Дати також видно біля середніх балів.'));
    if(data.can_set_dates)dates.append(btn('Вказати дату',()=>{
      const subject=select(subjects.filter(s=>!s.coursework_for).map(s=>[s.key,s.name]),subjectFilter.value||undefined),number=input({type:'number',min:1,max:100,step:1,value:1}),due=input({type:'date',required:false});
      sheet('Дата атестації','Порожня дата прибирає попередню дату.').append(form([field('Предмет',subject),field('Номер атестації',number),field('Дата',due)],'Зберегти дату',ctx=>save({action:'date',period:data.period,subject_key:subject.value,number:Number(number.value),due_date:due.value},ctx)));
    },'button secondary'));
    if(data.can_set_dates)dates.append(btn('Екзамен чи залік',()=>{
      const subject=select(subjects.filter(s=>!s.coursework_for).map(s=>[s.key,s.name]),subjectFilter.value||undefined);
      const control=select([['','Не вказано'],['exam','Екзамен'],['credit','Залік']],data.controls?.[subject.value]||'');
      subject.addEventListener('change',()=>{control.value=data.controls?.[subject.value]||'';});
      sheet('Підсумковий контроль','Студенти побачать поле лише для вибраного типу контролю.').append(form([field('Предмет',subject),field('Контроль',control)],'Зберегти',ctx=>save({action:'control',period:data.period,subject_key:subject.value,control:control.value||null},ctx)));
    },'button secondary'));
    draw();
    return [el('section',{class:'card group-journal-controls'},
      field('Предмет',subjectSelect),field('Пошук студента',search),
      rows(data.periods).length>1?field('Навчальний період',period):small(data.period.replace(':',' · семестр ')),
      data.hidden_students?small('Не показано студентів: '+data.hidden_students+'. Вони не дозволили показ оцінок групі.'):null,
      viewSwitch),tables,dates];
  }
  return {journalPage};
};
