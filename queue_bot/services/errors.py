class BotError(Exception):
    """Помилка бізнес-логіки. Текст показується користувачу."""


class PermissionDenied(BotError):
    pass


class NotFound(BotError):
    """Запису вже немає або його не існувало."""


class Conflict(BotError):
    """Дані змінилися, поки користувач дивився на старий екран."""


class UnreadableTable(BotError):
    """The photo was delivered and answered, but it is not a readable replacements table."""
