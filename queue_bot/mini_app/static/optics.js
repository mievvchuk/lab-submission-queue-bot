"use strict";
/* Рідка лінза для вкладок і перемикачів та відгук на натискання кнопок. */
window.createPI231Optics = function ({el, cleanups}) {
  function attachLiquidLens(container, { buttons, selectedIndex = 0, onSelect, persistent = false }) {
    if (!container || !buttons?.length) return null;
    const lens = el("span", { class: "liquid-lens", "aria-hidden": true });
    let selected = selectedIndex;
    let pointerId = null;
    let origin = null;
    let hovered = selected;
    let dragged = false;
    let suppressClickUntil = 0;
    let geometry = null;
    let moveFrame = null;
    let latestX = 0;
    let ready = false;
    const cleanup = persistent ? [] : cleanups;
    container.append(lens);
    container.classList.add("liquid-control");

    const measure = () => {
      geometry = {
        frame: container.getBoundingClientRect(),
        buttons: buttons.map((node) => node.getBoundingClientRect()),
      };
    };
    const rects = () => {
      if (!geometry) measure();
      return geometry.buttons;
    };
    const setLens = (index, x) => {
      const rect = rects()[index];
      const frame = geometry.frame;
      if (!frame?.width || !rect?.width) return;
      const width = rect.width;
      const center = Math.max(frame.left + width / 2,
        Math.min(frame.right - width / 2, x ?? rect.left + width / 2));
      lens.style.width = width + "px";
      lens.style.transform =
        "translate3d(" + (center - frame.left - width / 2) + "px, 0, 0)";
      if (!ready) {
        ready = true;
        window.requestAnimationFrame?.(() => lens.classList.add('lens-ready'));
      }
    };
    const nearest = (x) => {
      const rs = rects();
      return rs.reduce(
        (best, rect, index) =>
          Math.abs(rect.left + rect.width / 2 - x) <
          Math.abs(rs[best].left + rs[best].width / 2 - x)
            ? index
            : best,
        0,
      );
    };
    const render = (index, x) => {
      lens.hidden = index < 0;
      buttons.forEach((node, i) => {
        node.classList.toggle("selected", i === index);
        if (i === index) node.setAttribute("aria-current", "page");
        else node.removeAttribute("aria-current");
      });
      setLens(index, x);
    };
    const commit = (index) => {
      selected = index;
      render(index);
      onSelect(index);
    };
    const resetDrag = () => {
      if (moveFrame !== null) window.cancelAnimationFrame?.(moveFrame);
      moveFrame = null;
      pointerId = null;
      origin = null;
      dragged = false;
      container.classList.remove("liquid-dragging");
    };
    const cancel = () => {
      resetDrag();
      render(selected);
    };
    container.addEventListener("pointerdown", (event) => {
      if (container.classList.contains("bottom-nav") && window.innerWidth >= 1024) return;
      if (event.button !== undefined && event.button !== 0) return;
      measure();
      pointerId = event.pointerId;
      origin = { x: event.clientX, y: event.clientY };
      hovered = nearest(event.clientX);
      dragged = false;
      // A tap stays at the selected item. Only an intentional horizontal drag
      // captures the pointer and moves the glass; vertical scrolling is untouched.
    });
    container.addEventListener("pointermove", (event) => {
      if (event.pointerId !== pointerId || !origin) return;
      const dx = event.clientX - origin.x;
      const dy = event.clientY - origin.y;
      if (Math.abs(dy) > 12 && Math.abs(dy) > Math.abs(dx)) return cancel();
      if (!dragged && Math.abs(dx) <= 8) return;
      if (!dragged) {
        dragged = true;
        container.classList.add('liquid-dragging');
        container.setPointerCapture?.(pointerId);
      }
      hovered = nearest(event.clientX);
      latestX = event.clientX;
      if (moveFrame === null) {
        moveFrame = window.requestAnimationFrame?.(() => {
          moveFrame = null;
          setLens(hovered, latestX);
        }) ?? null;
      }
    });
    container.addEventListener("pointerup", (event) => {
      if (event.pointerId !== pointerId) return;
      if (!dragged) return cancel(); // Native click handles taps and keyboard activation.
      const next = nearest(event.clientX);
      resetDrag();
      suppressClickUntil = Date.now() + 300;
      commit(next);
      tg?.HapticFeedback?.selectionChanged?.();
    });
    container.addEventListener("pointercancel", cancel);
    cleanup.push(cancel);
    container.addEventListener("keydown", (event) => {
      if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
      event.preventDefault();
      commit(selected < 0 ? (event.key === 'ArrowRight' ? 0 : buttons.length-1)
        : (selected + (event.key === "ArrowRight" ? 1 : buttons.length - 1)) % buttons.length);
      buttons[selected].focus();
    });
    // Measure after insertion and whenever the control changes size. Disconnect
    // observers when a rerender removes the old control.
    if (window.ResizeObserver) {
      const observer = new window.ResizeObserver(() => { measure(); render(selected); });
      observer.observe(container);
      cleanup.push(() => observer.disconnect());
    }
    window.requestAnimationFrame?.(() => {
      if (container.isConnected) { measure(); render(selected); }
    });
    render(selected);
    return {
      activate: (index) => {
        if (Date.now() >= suppressClickUntil) commit(index);
      },
      commit,
      cancel,
      select: (index) => { selected = index; render(index); },
    };
  }
  function installPressOptics(root) {
    // Only interactive surfaces receive feedback, never a form/card parent.
    root.querySelectorAll?.('button:not(.nav-item), .lesson[role="button"]')
      .forEach((node) => {
        const clear = () => node.classList.remove('liquid-pressing');
        node.addEventListener('pointerdown', (event) => {
          if (node.disabled || (event.button !== undefined && event.button !== 0)) return;
          node.classList.add('liquid-pressing');
        });
        for (const event of ['pointerup', 'pointercancel', 'pointerleave', 'blur'])
          node.addEventListener(event, clear);
        cleanups.push(clear);
      });
  }
  return {attachLiquidLens, installPressOptics};
};
