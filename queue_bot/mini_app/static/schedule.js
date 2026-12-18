"use strict";
/* Екран розкладу: день, завтра, тиждень і їх завантаження. */
window.createPI231Schedule = function ({S, api, attachLiquidLens, badge, btn, design, el, empty, render, sectionTitle, small}) {
  function fetchDay(date) {
    return api("/schedule?date=" + encodeURIComponent(date));
  }

  function fetchWeek(date) {
    return api("/schedule?view=week&date=" + encodeURIComponent(date));
  }

  async function loadScheduleView(view, value) {
    if (S.busy) return;
    const epoch = ++S.epoch;
    S.scheduleView = view;
    S.scheduleDate = value || S.scheduleDate || S.data.today;
    S.scheduleLoading = true;
    S.scheduleError = null;
    S.loading = true;
    render();
    try {
      const data = await (view === "week" ? fetchWeek(S.scheduleDate) : fetchDay(S.scheduleDate));
      if (epoch !== S.epoch) return;
      if (view === "week") S.weekSchedule = data;
      else S.schedule = data;
      S.fatal = null;
    } catch (error) {
      if (epoch === S.epoch) {
        if (error.status === 401 || error.status === 403)
          S.fatal = error.message;
        else S.scheduleError = error.message;
      }
    } finally {
      if (epoch === S.epoch) {
        S.scheduleLoading = false;
        S.loading = false;
        render();
      }
    }
  }

  function loadSchedule(value) {
    return loadScheduleView("day", value);
  }

  function loadWeek(value) {
    return loadScheduleView("week", value);
  }

  function refreshSchedule() {
    return S.scheduleView === "week"
      ? loadWeek(S.scheduleDate)
      : loadSchedule();
  }
  function dayTimeline(day) {
    // Slots come from the server's bell schedule; actual lessons stay separate.
    const slots = day.slots || day.lessons;
    return slots.length ? el(
      "div",
      { class: "timeline" },
      slots.map(slot => design.lessonCard(slot, day.date)),
    ) : el("p", { class: "notice" }, "Занять немає.");
  }
  function scheduleDateLabel(date) {
    return new Date(date + "T12:00:00Z").toLocaleDateString("uk-UA", {
      day: "numeric",
      month: "long",
      timeZone: "Europe/Kyiv",
    });
  }
  function weekView() {
    return el(
      "div",
      { class: "week-schedule" },
      (S.weekSchedule || []).map((day) =>
        el(
          "section",
          {},
          sectionTitle(day.day, scheduleDateLabel(day.date)),
          day.source_day
            ? el(
                "p",
                { class: "notice" },
                "За розкладом: " +
                  day.source_day +
                  (day.working_day_archived ? " · Завершено" : ""),
              )
            : null,
          day.replacement_status ? el("p", { class: "notice" }, day.replacement_status) : null,
          dayTimeline(day),
        ),
      ),
    );
  }
  function scheduleState() {
    if (S.scheduleLoading)
      return el(
        "div",
        {
          class: "schedule-loading",
          role: "status",
          "aria-label": "Завантаження розкладу",
        },
        [1, 2, 3, 4, 5].map(() =>
          el(
            "div",
            { class: "lesson-skeleton" },
            el("i"),
            el("span", {}, el("b"), el("b"), el("b")),
          ),
        ),
      );
    return el(
      "div",
      { class: "schedule-state", role: "alert" },
      empty("Не вдалося завантажити розклад", S.scheduleError),
      btn("Спробувати знову", refreshSchedule, "button primary"),
    );
  }
  function tomorrow() {
    const date = new Date(S.data.today + "T12:00:00Z");
    date.setUTCDate(date.getUTCDate() + 1);
    return date.toISOString().slice(0, 10);
  }
  function schedulePage() {
    const data =
        S.scheduleView === "day" &&
        S.schedule?.date === S.scheduleDate &&
        !S.scheduleLoading &&
        !S.scheduleError
          ? S.schedule
          : null;
    const segmentChoices = [
      {
        label: "Сьогодні",
        selected: S.scheduleView === "day" && S.scheduleDate === S.data.today,
        select: () => loadSchedule(S.data.today),
      },
      {
        label: "Завтра",
        selected: S.scheduleView === "day" && S.scheduleDate === tomorrow(),
        select: () => loadSchedule(tomorrow()),
      },
      {
        label: "Тиждень",
        selected: S.scheduleView === "week",
        select: () => loadWeek(),
      },
    ];
    let segmentControl;
    const segmentButtons = segmentChoices.map((choice, index) =>
      btn(
        choice.label,
        () => segmentControl?.activate(index),
        choice.selected ? "selected" : "",
      ),
    );
    const segmentContainer = el("div", { class: "segments" }, segmentButtons);
    segmentControl = attachLiquidLens(segmentContainer, {
      buttons: segmentButtons,
      selectedIndex: segmentChoices.findIndex((choice) => choice.selected),
      onSelect: (index) => segmentChoices[index].select(),
    });
    return el(
      "main",
      {class:"page schedule-screen"},
      el("header", { class: "page-header" }, el("div", {}, el("h1", {}, "Розклад"))),
      segmentContainer,
      data?.source_day
        ? el(
            "p",
            { class: "notice" },
            (data.working_day_archived ? "Архівна робоча субота за розкладом: " : "Навчальний день за розкладом: ") +
              data.source_day +
              (data.working_day_archived ? " · Завершено" : ""),
          )
        : null,
      data
        ? el(
            "div",
            { class: "section-heading schedule-day" },
            el("div", {}, el("h2", {}, data.day), small(scheduleDateLabel(data.date))),
            badge(data.week_type === "denominator" ? "Знаменник" : "Чисельник"),
          )
        : null,
      S.scheduleLoading || S.scheduleError
        ? scheduleState()
        : S.scheduleView === "week"
          ? weekView()
          : data
            ? [
                data.replacement_status ? el("p", { class: "notice" }, data.replacement_status) : null,
                dayTimeline(data),
              ]
            : el("p", { class: "notice" }, "Занять немає."),
    );
  }
  return {loadSchedule, loadWeek, refreshSchedule, schedulePage};
};
