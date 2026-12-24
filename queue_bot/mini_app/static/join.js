"use strict";
/* Майстер запису в чергу: роботи → час → місце. */
window.createPI231Join = function (H, {glyph, button, card}) {
  const {S, el, btn, small, api, sheet, closeSheet, openQueue, toast} = H;
  function joinWizard(initial){
    let q=initial, step=q.labs?.length?1:3, labs=[], minutes=5, position=null, append=false, message='';
    if(q.entries?.some(row=>row.is_me)){closeSheet();toast('Ви вже в цій черзі.');return openQueue(q.id);}
    const panel=sheet('Стати в чергу',q.subject);panel.classList.add('join-modal');
    const progress=el('div',{class:'wizard-progress'}),body=el('div',{class:'wizard-panel'}),actions=el('div',{class:'modal-actions'});
    panel.append(progress,body,actions);
    const slotsPerPage = 10, positionLimit = 100;
    let slotPage = 0;
    const max=()=>q.labs.filter(l=>labs.includes(l.number)).reduce((sum,l)=>sum+l.max_minutes,0);
    let refreshing=false;
    const refresh=async()=>{
      const updated=await api('/queues/'+q.id);
      const hadLabs=q.labs.length>0;
      q=updated;
      if(append && q.append_position == null) append=false;
      if(position!=null && (q.entries?.some(s=>s.position===position&&!s.vacant)
          ||q.join_slots?.some(s=>s.number===position&&s.state!=='free'))){
        position=null;
        message='Обране місце вже зайняте. Оберіть інше вільне місце.';
      }
      const available=labs.filter(number=>q.labs.some(l=>l.number===number));
      if(hadLabs!==Boolean(q.labs.length)||available.length!==labs.length){
        labs=available;
        step=q.labs.length?1:3;
        minutes=5;
        message='Перелік робіт змінився. Перевірте свій вибір.';
      }else if(labs.length&&minutes>max()){
        minutes=max();
        step=2;
        message='Ліміт часу змінився. Перевірте тривалість здачі.';
      }
    };
    const submit=async()=>{
      if(S.busy||refreshing)return;
      S.busy=true; draw();
      try{
        const result=await api('/queues/'+q.id+'/join',{...(q.labs.length?{labs,minutes}:{}),...(!append?{position}:{})});
        closeSheet();await H.load();joinSuccess(q,{...result,labs,minutes});
      }catch(error){
        message=error.message;
        if(error.status===401||error.status===403){closeSheet();await H.load();}
        else {
          if(position!==null)slotPage=Math.floor((position-1)/slotsPerPage);
          try{await refresh();}catch(_){}
          body.scrollTop=0;
        }
      }finally{S.busy=false;if(panel.isConnected)draw();}
    };
    function draw(){
      const hasLabs=q.labs.length>0;
      const choosingPlace=step===3;
      const alreadyJoined=q.entries?.some(row=>row.is_me);
      progress.hidden=!hasLabs;
      if(hasLabs)progress.replaceChildren(...['Лабораторні','Час','Місце'].map((label,index)=>{
        const number=index+1;
        return el('div',{class:number===step?'active':number<step?'done':'','aria-current':number===step?'step':null},
          el('span',{},number<step?glyph('check-lg'):number),el('small',{},label));
      }));
      body.replaceChildren();
      if(message)body.append(el('p',{class:'notice',role:'alert'},message));
      if(alreadyJoined)body.append(el('p',{class:'notice'},'Ви вже в цій черзі.'),button('Переглянути свій запис',()=>{closeSheet();openQueue(q.id);},'secondary'));
      if(step===1){
        body.append(el('h3',{},'Які лабораторні здаватимете?'),el('p',{},'Можна обрати кілька. Їхні ліміти часу сумуються.'),el('div',{class:'lab-grid'},q.labs.map(l=>el('button',{type:'button',class:labs.includes(l.number)?'selected':'','aria-pressed':String(labs.includes(l.number)),onclick:()=>{labs=labs.includes(l.number)?labs.filter(n=>n!==l.number):[...labs,l.number].sort((a,b)=>a-b);minutes=Math.min(minutes,Math.max(5,max()));draw();}},el('span',{},'Лабораторна №'+l.number),el('small',{},'до '+l.max_minutes+' хв'),labs.includes(l.number)?glyph('check-circle-fill'):null))));
      } else if(step===2){
        body.append(el('h3',{},'Скільки часу плануєте?'),el('p',{},'Доступний час: від 5 до '+max()+' хв.'),el('div',{class:'time-picker'},el('button',{type:'button','aria-label':'Зменшити час',disabled:minutes<=5,onclick:()=>{minutes=Math.max(5,minutes-5);draw();}},glyph('dash-lg')),el('div',{},el('strong',{},minutes),el('span',{},'хвилин')),el('button',{type:'button','aria-label':'Збільшити час',disabled:minutes>=max(),onclick:()=>{minutes=Math.min(max(),minutes+5);draw();}},glyph('plus-lg'))),el('div',{class:'time-presets'},[5,10,15,20,25,30,40,60,80].filter(n=>n<=max()).map(n=>btn(n+' хв',()=>{minutes=n;draw();},minutes===n?'active':''))));
      } else {
        const first = slotPage * slotsPerPage + 1;
        const last = Math.min(first + slotsPerPage - 1, positionLimit);
        const reported = new Map((q.join_slots || []).map(slot => [slot.number, slot.state]));
        const occupied = new Set((q.entries || []).filter(entry => !entry.vacant).map(entry => entry.position));
        const slots = Array.from({length: last - first + 1}, (_, index) => {
          const number = first + index;
          const state = reported.get(number) || (occupied.has(number) ? 'busy' : 'free');
          const selected = position === number;
          return el('button', {
            type: 'button', class: state + (selected ? ' selected' : ''),
            'data-position': number, disabled: state !== 'free' || q.status !== 'open',
            'aria-label': 'Місце ' + number + ', ' + (state === 'free' ? 'вільне' : state === 'yours' ? 'ваше' : 'зайняте'),
            'aria-pressed': String(selected),
            onclick: () => {
              position = number;
              append = false;
              message = '';
              draw();
              body.querySelector('[data-position="' + number + '"]')?.focus({preventScroll: true});
            },
          }, el('strong', {}, number));
        });
        const pageButton = (direction, label, icon, disabled) => el('button', {
          type: 'button', class: 'icon-button', 'aria-label': label, 'data-slot-direction': direction, disabled,
          onclick: () => {
            slotPage += direction;
            draw();
            const target=body.querySelector('[data-slot-direction="' + direction + '"]:not(:disabled)')
              || body.querySelector('.slot-pages button:not(:disabled)');
            target?.focus({preventScroll: true});
          },
        }, glyph(icon));
        const selectedLabs=labs.length>3?'Робіт: '+labs.length:'Лаб. '+labs.map(number=>'№'+number).join(', ');
        body.append(
          el('div',{class:'section-heading'},el('div',{},
            el('h3',{},q.status==='open'?'Оберіть вільне місце':'Запис у цю чергу закрито'),
            hasLabs?small(selectedLabs+' · '+minutes+' хв'):null),
            el('button',{type:'button',class:'icon-button','aria-label':'Оновити місця',disabled:refreshing,onclick:async()=>{
              if(refreshing||S.busy)return;
              refreshing=true;message='';draw();
              try{await refresh();}catch(error){message=error.message;}
              finally{refreshing=false;draw();}
            }},glyph('arrow-clockwise'))),
          el('div', {class: 'slot-legend'}, [['free','Вільне'],['busy','Зайняте'],['chosen','Обране']].map(([state,label])=>el('span',{},el('i',{class:state}),label))),
          el('div', {class: 'slots', role: 'group', 'aria-label': 'Місця від ' + first + ' до ' + last}, slots),
          el('div', {class: 'slot-pages'},
            pageButton(-1, 'Попередні місця', 'chevron-left', first === 1),
            el('span', {}, 'Місця ' + first + '–' + last,
              position !== null && (position < first || position > last) ? ' · обрано №' + position : null),
            pageButton(1, 'Наступні місця', 'chevron-right', last === positionLimit)),
          q.append_position == null
            ? small(q.count >= positionLimit ? 'Усі місця зайняті.' : 'Оберіть вільний номер зі списку.')
            : button('Додатися в кінець · місце №'+q.append_position,()=>{append=true;position=null;message='';draw();},append?'primary':'secondary','arrow-right-circle'),
        );
      }
      const selectedPosition=append?q.append_position:position;
      const confirmLabel=S.busy?'Записую…':selectedPosition===null?'Підтвердити запис':'Зайняти місце №'+selectedPosition;
      const next=choosingPlace?button(confirmLabel,submit,'primary','check2-circle')
        :button('Продовжити',()=>{step++;body.scrollTop=0;draw();},'primary');
      next.disabled=refreshing||S.busy||alreadyJoined||q.status!=='open'||(step===1&&!labs.length)||(choosingPlace&&selectedPosition===null);
      const firstStep=!hasLabs||step===1;
      actions.replaceChildren(button(firstStep?'Скасувати':'Назад',()=>{if(firstStep)closeSheet();else{step--;body.scrollTop=0;draw();}},'secondary'),next);
      if(S.busy)panel.querySelectorAll('button').forEach(n=>n.disabled=true);
    }
    draw();
  }
  function joinSuccess(q,result){
    const panel=sheet('Ви в черзі!','');panel.classList.add('success-modal');
    panel.querySelector('.section-heading')?.remove();panel.querySelector(':scope > .muted')?.remove();
    panel.append(el('div',{class:'success-check'},glyph('check-lg')),el('h2',{},'Ви в черзі!'),el('p',{class:'success-place'},'Місце №'+result.position),card('summary-card',el('div',{},el('span',{},'Предмет'),el('strong',{},q.subject)),q.labs.length?el('div',{},el('span',{},'Лабораторні'),el('strong',{},result.labs.map(n=>'№'+n).join(', '))):null,q.labs.length?el('div',{},el('span',{},'Планований час'),el('strong',{},result.minutes+' хв')):null),el('div',{class:'modal-actions'},button('Готово',closeSheet,'secondary'),button('Переглянути чергу',()=>{closeSheet();openQueue(q.id);},'primary')));
  }
  return {joinWizard};
};
