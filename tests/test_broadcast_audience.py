from queue_bot.services import updates, users


def test_removed_and_blocked_students_receive_no_broadcasts(conn, make_user):
    for uid, name in ((1, 'Петренко Іван'), (2, 'Коваль Андрій'), (3, 'Мельник Софія')):
        make_user(uid, name)
    users.admin_delete_user(conn, 100, users.get_user(conn, 2)['id'])
    conn.execute('UPDATE users SET is_blocked = TRUE WHERE telegram_id = 3')
    assert updates.get_active_user_ids(conn) == [1]
