# Mini App interface

The interface uses native DOM components. The [original design reference](https://www.figma.com/make/OTqIq707sOJBGBTfjEhIjO/) informed the layout. The current implementation lives in `queue_bot/mini_app/static/`.

- `design.js` renders the main screens, shared controls, and signup steps.
- `design.css` and `design-adapter.css` style responsive components and forms.
- `features.js` handles the gradebook, history, support, and management screens.
- `app.js` connects routing, Telegram controls, and API calls.

Local assets include Manrope and Bootstrap Icons. Keep their license files when updating assets. The production frontend runs without a separate build step.

## Interaction checks

Check narrow screens, long subject names, keyboard focus, and reduced motion. Verify that a cancelled signup stays closed when a response arrives late. A student must be able to choose a free position, recover from an occupied position, and return from a subject or session to the correct parent screen.

The exchange screen distinguishes incoming and outgoing requests. Only recipients can accept or decline. The server validates entry revisions and expiration.

Run `node scripts/check_figma_design.cjs [path-to-playwright] [optional-output-directory]` with local fixtures. Review the generated screenshots and any overflow or interaction failures. Use the backend tests for competing reservations and authorization.
