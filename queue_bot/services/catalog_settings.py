"""One in-memory snapshot of private settings for the bot process."""
import json

settings = {}


def initialize(conn):
    from queue_bot.services.lab_catalog import validate_catalog

    row = conn.execute("SELECT value FROM bot_state WHERE key = 'catalog_settings_v1'").fetchone()
    data = json.loads(row["value"]) if row else {}
    if not isinstance(data, dict):
        raise ValueError("Invalid catalog settings")
    validate_catalog(data.get("labs", {}))
    settings.clear()
    settings.update(data)
