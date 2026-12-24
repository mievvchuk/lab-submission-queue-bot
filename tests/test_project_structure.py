import json
import os
from pathlib import Path
import subprocess
import sys


ROOT = Path(__file__).resolve().parents[1]


EXPECTED_ROUTER_ORDER = [
    {
        "message": [
            "automatic_lesson_notice",
            "custom_late_time",
            "turn_time"
        ],
        "callback_query": [
            "automatic_lesson_callback",
            "attendance_answer",
            "attendance_answer",
            "finish_turn",
            "correct_attendance"
        ]
    },
    {
        "message": [
            "handle_text_replacement",
            "student_queues_section",
            "student_queues_section",
            "schedule_section",
            "open_journal",
            "open_journal",
            "open_labs",
            "open_labs",
            "open_group",
            "open_group",
            "admin_panel",
            "home",
            "home",
            "open_app",
            "open_app",
            "retired_button",
            "profile",
            "profile",
            "help_command",
            "help_command",
            "go_back",
            "go_back",
            "journal_grade_series",
            "journal_grade",
            "journal_due_date"
        ],
        "callback_query": [
            "labs_callback",
            "help_callback",
            "profile_callback",
            "journal_action"
        ]
    },
    {
        "message": [
            "start_ban",
            "receive_days",
            "confirm_ban"
        ]
    },
    {
        "message": [
            "start",
            "register",
            "choose_subgroup",
            "start_bug_report",
            "start_bug_report",
            "receive_bug_report",
            "admin_view_bug_reports",
            "admin_send_bug_reply"
        ],
        "callback_query": [
            "save_subgroup",
            "admin_resolve_bug_callback",
            "admin_reply_bug_callback"
        ]
    },
    {
        "message": [
            "cmd_link_group",
            "handle_polls_button",
            "admin_start_create_poll",
            "admin_receive_poll_question",
            "admin_receive_poll_options",
            "admin_handle_poll_settings",
            "admin_receive_poll_timer",
            "admin_confirm_and_publish_poll",
            "admin_view_active_polls",
            "admin_polls_history",
            "admin_group_chat_settings",
            "admin_save_group_chat_id"
        ],
        "callback_query": [
            "student_view_poll_results",
            "student_request_poll_ballot",
            "admin_poll_chart_callback",
            "admin_refresh_poll_live",
            "admin_stop_poll_early"
        ],
        "poll": [
            "on_telegram_poll_update"
        ],
        "poll_answer": [
            "on_telegram_poll_answer"
        ]
    },
    {
        "message": [
            "admin_category_queues",
            "admin_view_subjects_menu",
            "admin_pick_pair_plan",
            "admin_pair_plan_subject_selected",
            "admin_save_pair_plan",
            "admin_add_teacher_start",
            "admin_add_teacher_subject_picked",
            "admin_add_teacher_name_received",
            "admin_add_new_subject_start",
            "admin_add_new_subject_name_received",
            "admin_add_new_subject_teacher_received",
            "admin_rename_subject_start",
            "admin_rename_subject_picked",
            "admin_rename_subject_name_received",
            "admin_remove_teacher_start",
            "admin_remove_teacher_subject_picked",
            "admin_remove_teacher_confirmed",
            "admin_delete_subject_start",
            "admin_delete_subject_picked",
            "admin_delete_subject_confirmed",
            "admin_category_schedule",
            "admin_add_replacement_photo_hint",
            "admin_working_saturday_btn",
            "admin_category_users",
            "admin_list_users_start",
            "admin_paginate_users",
            "admin_open_user_card",
            "admin_start_add_user",
            "admin_finish_add_user",
            "admin_start_search_user",
            "admin_finish_search_user",
            "admin_ask_edit_name",
            "admin_receive_new_name",
            "admin_confirm_new_name",
            "admin_toggle_user_block",
            "admin_ask_delete_user",
            "admin_confirm_delete_user",
            "admin_category_settings",
            "receive_student_names",
            "student_receive_number",
            "student_receive_rename",
            "show_blocked_list",
            "unblock_student_click",
            "admins_menu",
            "list_admins_message",
            "admin_roles_message",
            "ask_admin_id",
            "receive_admin_id",
            "choose_admin_to_remove",
            "confirm_remove_admin_text",
            "start_broadcast_flow",
            "preview_broadcast_message",
            "perform_broadcast",
            "start_maintenance_prompt",
            "process_maintenance_time_entry",
            "disable_maintenance"
        ],
        "callback_query": [
            "admin_queue_list_callback",
            "admin_queue_callback",
            "admin_entry_callback",
            "admin_set_working_saturday_day",
            "admin_pick_working_saturday_day",
            "admin_parity_working_saturday",
            "admin_set_parity_working_saturday",
            "admin_cancel_working_saturday",
            "admin_pairs_working_saturday",
            "admin_set_pairs_working_saturday",
            "admin_view_working_saturday_schedule",
            "admin_other_working_saturdays",
            "admin_goto_working_saturday",
            "admin_back_working_saturday",
            "admin_broadcast_working_saturday_prompt",
            "admin_broadcast_working_saturday_send",
            "admin_role_callback"
        ]
    },
    {
        "message": [
            "show_today_schedule",
            "show_tomorrow_schedule",
            "show_week_schedule",
            "show_remaining_pairs",
            "show_base_schedule",
            "show_replacements",
            "show_replacements",
            "handle_photo_replacement",
            "process_field_value_text",
            "open_schedule_editor",
            "open_schedule_editor",
            "save_schedule_pair"
        ],
        "callback_query": [
            "switch_schedule_view",
            "reject_recognition",
            "confirm_recognition",
            "edit_replacement_draft",
            "select_schedule_day",
            "return_to_schedule_days",
            "select_schedule_pair",
            "confirm_channel_import",
            "edit_channel_result"
        ]
    },
    {
        "message": [
            "queue_search_text",
            "handle_join_number",
            "student_suggest_teacher_pick_subject",
            "student_suggest_teacher_subject_selected",
            "student_suggest_teacher_name_received",
            "student_suggest_new_subject_start",
            "student_suggest_new_subject_name_received",
            "student_suggest_new_subject_teacher_received",
            "receive_lab_count",
            "receive_planned_minutes",
            "receive_passed_labs"
        ],
        "callback_query": [
            "queue_search_page",
            "queue_history",
            "queue_search_select",
            "queue_action",
            "swap_accept",
            "swap_decline",
            "swap_request_from_notification",
            "new_queue_step",
            "owner_approve_subject_request",
            "owner_reject_subject_request",
            "legacy_view_queue",
            "legacy_button_finish",
            "legacy_ask_leave",
            "lab_selection_callback",
            "passed_selection_callback",
            "minutes_choice_callback"
        ]
    },
    {
        "message": [
            "unknown_message"
        ],
        "callback_query": [
            "stale_button"
        ]
    }
]


def test_router_registration_order_is_preserved():
    from queue_bot.routing import ordered_routers
    actual = [{event: [h.callback.__name__ for h in observer.handlers] for event, observer in r.observers.items() if observer.handlers} for r in ordered_routers()]
    assert actual == EXPECTED_ROUTER_ORDER


def read_config(tmp_path, values, cwd=None):
    env_path = tmp_path / 'settings.env'
    env_path.write_text(values, encoding='utf-8')
    env = {k: v for k, v in os.environ.items() if k not in {'OWNER_ID', 'INITIAL_ADMIN_IDS', 'RECOGNITION_PROVIDER', 'RECOGNITION_API_KEY', 'NVIDIA_API_KEY', 'OPENAI_API_KEY', 'NVIDIA_MODEL', 'SUBJECTS_PATH', 'SCHEDULE_PATH', 'PORT'}}
    env.update(ENV_FILE=str(env_path), PYTHONPATH=str(ROOT))
    code = ('import json; from queue_bot import config; '
            'print(json.dumps({"owner": config.OWNER_ID, "model": config.NVIDIA_MODEL, '
            '"recognition_provider": config.RECOGNITION_PROVIDER, '
            '"subjects_exist": hasattr(config, "SUBJECTS_PATH"), '
            '"port": config.PORT, "admins": config.get_initial_admin_ids()}))')
    return json.loads(subprocess.check_output([sys.executable, '-c', code], env=env, cwd=cwd or ROOT, text=True))


def test_env_file_configures_owner_model_and_port_independent_of_cwd(tmp_path):
    result = read_config(tmp_path, 'OWNER_ID=100\nINITIAL_ADMIN_IDS=100,200\nNVIDIA_API_KEY=nvapi-test\nNVIDIA_MODEL=custom-vision\nPORT=9090\n', cwd=tmp_path)
    assert result == {'owner': 100, 'model': 'custom-vision', 'recognition_provider': 'nvidia',
                      'subjects_exist': False, 'port': 9090, 'admins': [100, 200]}


def test_replacement_recognition_requires_an_nvidia_key(tmp_path):
    for values, provider in [
        ('', 'disabled'),
        ('RECOGNITION_PROVIDER=ocr\n', 'disabled'),
        ('RECOGNITION_PROVIDER=ocr\nRECOGNITION_API_KEY=nvapi-test\n', 'nvidia'),
        ('RECOGNITION_API_KEY=nvapi-deployment\n', 'nvidia'),
        ('RECOGNITION_API_KEY=sk-or-other-provider\n', 'disabled'),
        ('OPENAI_API_KEY=nvapi-wrong-variable\n', 'disabled'),
        ('NVIDIA_API_KEY=nvapi-test\nRECOGNITION_API_KEY=sk-or-other-provider\n', 'nvidia'),
    ]:
        assert read_config(tmp_path, values)['recognition_provider'] == provider


def test_owner_has_no_personal_fallback(tmp_path):
    result = read_config(tmp_path, '')
    assert result['owner'] == 0
    assert result['admins'] == []


def test_package_entrypoint_imports_without_starting_bot():
    from queue_bot import application, web
    assert callable(application.main)
    assert callable(web.run_web_server)


def test_preflight_checks_environment_without_printing_secrets(tmp_path):
    env_path = tmp_path / 'preflight.env'
    env_path.write_text('OWNER_ID=100\nBOT_TOKEN=offline-secret-token\nDATABASE_URL=postgresql://example.invalid/unreachable\nRECOGNITION_PROVIDER=disabled\n', encoding='utf-8')
    env = dict(os.environ, ENV_FILE=str(env_path))
    for key in ['OWNER_ID', 'BOT_TOKEN', 'DATABASE_URL', 'RECOGNITION_PROVIDER']:
        env.pop(key, None)
    result = subprocess.run([sys.executable, '-m', 'queue_bot.check_config'], cwd=ROOT, env=env, capture_output=True, text=True)
    assert result.returncode == 0
    assert 'Configuration OK' in result.stdout
    assert 'offline-secret-token' not in result.stdout
    assert 'postgresql://' not in result.stdout
