# Mini App interface

The interface uses native DOM components. The recurring motif is a line of marks: one mark per person ahead in the queue, one per lab in the progress view. The implementation lives in `queue_bot/mini_app/static/`.

- `design.js` holds shared elements, navigation, queue screens, profile and sign-in.
- `home.js` renders the student and coordinator home, labs and group pages.
- `join.js` is the signup wizard; `help.js` is the help page with video guides.
- `queue.js` builds queue detail actions, lab/time forms and administrator entry actions.
- `schedule.js` loads and renders the timetable; `optics.js` adds tab and press feedback.
- `features.js` handles history, support and management screens; `journal.js` renders the gradebook.
- `app.js` connects routing, Telegram controls, theme and API calls.
- `app.css` is the single stylesheet. Colours, spacing, radii and type sizes are tokens at the top; use them instead of raw values. Theme follows Telegram by default; users can override it in «Профіль» → «Оформлення».

All user-facing copy addresses the student as «ви», and action names match the Telegram bot (`queue_bot/handlers/ui.py`).

Local assets include Manrope and Bootstrap Icons. Keep their license files when updating assets. The production frontend runs without a separate build step.

## Interaction checks

Check narrow screens, long subject names, keyboard focus, and reduced motion. Verify that a cancelled signup stays closed when a response arrives late. A student must be able to choose a free position, recover from an occupied position, and return from a subject or session to the correct parent screen.

The exchange screen distinguishes incoming and outgoing requests. Only recipients can accept or decline. The server validates entry revisions and expiration.

Run `node --test tests/mini_app_frontend.test.cjs tests/mini_app_features.test.cjs tests/pwa_install.test.cjs` for automated interface checks. Use the backend tests for competing reservations and authorization.
