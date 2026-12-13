"""One in-memory snapshot of private settings for the bot process."""
from queue_bot.storage import catalog, catalog_migration

settings = {}


def initialize(conn):
    from queue_bot.services.lab_catalog import validate_catalog

    catalog_migration.migrate(conn)
    data = catalog.read_settings(conn)
    validate_catalog(data.get("labs", {}))
    settings.clear()
    settings.update(data)
