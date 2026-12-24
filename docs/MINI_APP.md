# Telegram Mini App

The Mini App shares its database and application services with the bot. Telegram users open it from the menu beside the message field. The app also supports browser sign-in when Telegram Login is configured.

## Connect the app

1. Serve the application over HTTPS. Set `MINI_APP_URL` to the public address ending in `/app/`.
2. Restart the bot and open a private chat. Check that the menu opens the expected service.
3. Open the app from Telegram and verify the signed-in profile. The backend validates Telegram initialization data. A browser session requires a separate login flow.

## Browser and installed app access

Configure Telegram Login for the same bot. Use the public origin, such as `https://your-bot.onrender.com`, and the exact redirect URI `https://your-bot.onrender.com/auth/telegram/callback`. Set `TELEGRAM_LOGIN_CLIENT_ID` and `TELEGRAM_LOGIN_CLIENT_SECRET` on the server. Leave both empty for Telegram-only access.

The browser flow uses an authorization code and PKCE. If confirmation succeeds but the session does not open, check the origin, callback path, HTTPS, and browser cookie settings. Complete the flow in the same browser. Never paste login URLs containing authorization codes into reports.

## Screens

| Screen | Actions |
| --- | --- |
| Home | See your place, the next class, open queues and lab progress. In administrator mode: current queues and group management. |
| Queue | Search and filter, join, edit entries, report completion, open history. Administrators pause, close and archive queues. |
| Labs | See which labs are passed and which remain. In administrator mode this tab opens the student list. |
| Profile | Open the group, labs, exchanges, proposals, settings, help and the mode switch. |

The schedule opens from Home.

Without a connection the app keeps the last loaded data and shows its time. Private data is not stored on the device. The server checks each action. Telegram handles native polls. See [Administrator navigation](ADMIN_NAVIGATION.md).

## Verification

Check Telegram Back and the visible Back control from the same screen. A modal closes before the underlying page changes. Verify the installed app after a release by comparing the deployed HTML and script versions. The service worker and manifest support installation on compatible browsers. The [interface guide](FIGMA_DESIGN.md) covers local layout tests.
