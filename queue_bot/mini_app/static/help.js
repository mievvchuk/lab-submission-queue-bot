"use strict";
/* Допомога: поширені питання та відеоінструкції. */
window.createPI231Help = function (H, {glyph, button, card, heading}) {
  const {el, btn, small, sheet, openFeature} = H;
  // Тексти довідки повторюють розділи /help у боті й назви кнопок мініапки.
  const helpTopics=[
    ['Як стати в чергу?','Відкрийте «Черга» й оберіть предмет. У картці черги натисніть «Стати в чергу», позначте лабораторні, оберіть час здачі та вільне місце й підтвердьте запис.'],
    ['Що робити після здачі?','Натисніть «Позначити здані роботи». Якщо здали не все, позначте фактично здані — місце збережеться. «Завершити підхід» переносить решту робіт у кінець черги.'],
    ['Як помінятися місцями?','У картці черги натисніть на іншого учасника або «Запропонувати обмін». На відповідь є 10 хвилин. «Хочу вище» й «Хочу нижче» показують іншим, що ви готові до обміну.'],
    ['Що робити, якщо місце зайняли?','Сітка місць оновиться й запропонує інше вільне. Обрані лабораторні й час збережуться.'],
    ['Чому не приходять сповіщення?','Сповіщення надходять у чат із ботом у Telegram. Перевірте, що ви запускали бота, не заблокували його й дозволили сповіщення.'],
    ['Як змінити тему?','«Профіль» → «Оформлення». За замовчуванням мініапка бере світлу чи темну тему з Telegram.'],
  ];
  function helpPage(){
    return el('main',{class:'page make-help'},heading('Допомога',null,H.goBack),
      el('div',{class:'detail-main'},
        el('div',{class:'section-heading'},el('h2',{},'Поширені питання')),
        card('faq',helpTopics.map(([question,answer],i)=>{
          const content=el('p',{hidden:i!==0},answer);
          const control=el('button',{type:'button','aria-expanded':String(i===0),onclick:()=>{content.hidden=!content.hidden;control.setAttribute('aria-expanded',String(!content.hidden));}},el('strong',{},question),glyph('chevron-down'));
          return el('div',{class:'faq-item'},control,content);
        })),
        videoGuides(),
        card('help-contact',el('h3',{},'Не знайшли відповіді?'),el('p',{class:'muted'},'Опишіть проблему й додайте скриншот — староста відповість у «Зверненнях».'),
          el('div',{class:'action-row'},button('Нове звернення',()=>openFeature('bugs'),'primary','plus-lg'),button('Мої звернення',()=>openFeature('bugs'),'secondary','chat-left-text')))));
  }
  function videoGuides(){
    return el('section',{class:'video-guides'},el('div',{class:'section-heading'},el('h2',{},'Відеоінструкції'),small('По 40 секунд, зі звуком і субтитрами')),
      el('div',{class:'video-guide-grid'},(window.PI231VideoGuides||[]).map(guide=>btn([
        el('span',{class:'video-guide-cover'},el('img',{src:guide.poster,alt:'',loading:'lazy',decoding:'async'}),el('span',{class:'video-guide-play','aria-hidden':'true'},glyph('play-fill')),el('span',{class:'video-guide-duration'},guide.duration+' с')),
        el('span',{class:'video-guide-copy'},el('strong',{},glyph(guide.icon),' '+guide.title),el('small',{},guide.description)),
      ],()=>openVideoGuide(guide),'card video-guide-card'))));
  }
  function openVideoGuide(guide){
    const panel=sheet(guide.title,
      'Навчальний приклад на тестових даних. Увімкніть звук, щоб почути пояснення. За потреби оберіть повільніший темп під відео.');panel.classList.add('video-guide-dialog');
    const error=el('p',{class:'notice',hidden:true,role:'alert'},'Не вдалося завантажити відео. Спробуйте відкрити його окремо або прочитайте кроки нижче.');
    const video=el('video',{class:'guide-video',controls:true,playsInline:true,preload:'metadata',poster:guide.poster,onerror:()=>{error.hidden=false;}},el('source',{src:guide.src,type:'video/mp4'}),el('track',{src:guide.captions,kind:'captions',srclang:'uk',label:'Українські підписи'}));
    const speed=el('select',{'aria-label':'Швидкість відео',onchange:event=>{const rate=Number(event.target.value);if([0.75,1,1.25].includes(rate))video.playbackRate=rate;}},el('option',{value:'0.75'},'0,75× · повільніше'),el('option',{value:'1',selected:true},'1× · звичайно'),el('option',{value:'1.25'},'1,25× · швидше'));
    panel.append(video,error,el('label',{class:'guide-speed'},el('span',{},'Швидкість'),speed),el('details',{class:'guide-transcript'},el('summary',{},'Текстова інструкція'),el('ol',{},guide.steps.map(step=>el('li',{},step)))),el('a',{class:'button secondary',href:guide.src,target:'_blank',rel:'noopener'},'Відкрити відео окремо'));
  }
  return {helpPage};
};
