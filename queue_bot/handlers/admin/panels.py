"""Admin panels handlers."""
from .common import (
    AdminPanelState,
    FSMContext,
    Message,
    admins,
    get_admin_reply_menu,
    queues,
)


async def admin_panel_open(message: Message, state: FSMContext, conn):
    admins.require_admin(conn, message.from_user.id)
    await state.clear()
    await state.set_state(AdminPanelState.in_main_menu)
    await state.update_data(ui_mode='admin')

    info_lines = ["🛡 <b>Адмінка</b>"]
    try:
        from queue_bot.services import polls
        from queue_bot.services.maintenance import is_maintenance_active
        act_q = len(queues.list_sessions(conn, ("open", "closed")))
        act_p = len(polls.list_polls(conn, status="active", limit=50))
        maint_str = "🛠 техроботи" if is_maintenance_active(conn) else "🟢 працює"
        info_lines.append(f"Черг: <b>{act_q}</b> · опитувань: <b>{act_p}</b> · бот: <b>{maint_str}</b>")
    except Exception:
        pass
    info_lines.append("Оберіть розділ на клавіатурі внизу. «🏠 Меню» — повернутися до студентського меню.")
    await message.answer(
        "\n".join(info_lines),
        reply_markup=get_admin_reply_menu(is_owner=admins.is_owner(conn, message.from_user.id)),
    )


async def admin_category_queues(message: Message, state: FSMContext, conn, subjects):
    from .queues import admin_pick_active_queues
    await admin_pick_active_queues(message, state, conn, subjects)
