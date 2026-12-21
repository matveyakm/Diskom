  insert into ${DB_TABLENAME}
  (
    name,
    description,
    status,
    prefix,
    prefix_number,
    level,
    is_group,
    id_group,
    ref,
    output_order,
    icon,
    table_columns,
    table_title,
    item_title,
    item_fields,
    on_save_new,
    on_save_edit,
    on_acceptance,
    on_delete,
    privileges,
    related_documents,
    printing_template,
    id_transaction
  ) values (
    'Формирование роли',
    'Формирование роли',
    1,
    0,
    'ПР-',
    1,
    FALSE,
    2,
    'role_formation_document',
    1,
    'document.png',
    '{
      "columns": [
        { "field": "status", "label": "", "type": "status", "hidden": false },
        { "field": "ddate", "label": "Дата", "hidden": false },
        { "field": "dnumber", "label": "Номер", "hidden": false },
        { "field": "note", "label": "Примечание", "hidden": false },
        { "field": "id_role", "label": "Роль", "hidden": false },
        { "field": "id_system_object", "label": "Объект доступа", "hidden": false },
        { "field": "id_privilege", "label": "Привилегия", "hidden": false }
      ]
    }',
    'Журнал документов формирования роли',
    'Документ формирования роли',
    '{
      "fields": [
        { "field": "id", "label": "", "hidden": true, "required": false },
        { "field": "ddate", "label": "Дата", "hidden": false, "required": true, "default": "now()" },
        { "field": "dnumber", "readonly": true, "label": "Номер", "hidden": false, "required": true },
        { "field": "name", "label": "Название", "hidden": false, "required": false, "default": "" },
        { "field": "note", "label": "Примечание", "hidden": false, "required": false, "default": "" },
        { "field": "id_role", "label": "Роль", "hidden": true, "required": false, "default": 1 },
        { "field": "id_system_object", "label": "Объект доступа", "hidden": true, "required": false, "default": 0 },
        { "field": "id_privilege", "label": "Привилегия", "hidden": true, "required": false, "default": 0 }
      ]
    }',
    '{
        "action": "onSaveNew",
        "processing":
        [
            {
                "Step": 1,
                "method": "post",
                "end_point": "role_formation_document",
                "fields":
                [
                    {"status": 1}
                ],
                "FK":
                [
                    {"id": "id"}
                ],
                "compensate": {"method": "delete", "end_point": "role_formation_document", "filter": {"id_transaction": "id_transaction"}}
            }
        ]
    }',
    '{
        "action": "onSaveEdit",
        "processing":
        [
            {
                "Step": 1,
                "method": "put",
                "end_point": "role_formation_document",
                "filter": "id",
                "conditions": [
                    {"status": 1}
                ],
                "fields":
                [
                    {"status": 1}
                ],
                "compensate": {"method":"put","end_point":"role_formation_document","filter":"id","map":{"status":"status"}}
            }
        ]
    }',
    -- Превью confirm: шаги с "hide_in_preview": true скрываются (контракт: frontend/src/shared/api/actionPipeline/effects.ts).
    '{
    "action": "onAcceptance",
        "processing":
        [
            {
                "Step": 1,
                "method": "get",
                "hide_in_preview": true,
                "end_point": "role_formation_document",
                "filter":"id",
                "conditions":
                [
                    {"status": 1}
                ],
                "FK":
                [
                    {"id": "id"},
                    {"ddate":"ddate"},
                    {"dnumber":"dnumber"},
                    {"note":"note"},
                    {"id_role":"id_role"},
                    {"id_system_object":"id_system_object"},
                    {"id_privilege":"id_privilege"},
                    {"prefix":"prefix"},
                    {"id_transaction":"id_transaction"}
                ]
            },
            {
                "Step": 2,
                "method": "post",
                "end_point": "role_privilege_data_ledger",
                "map": [
                    {"balance": 1},
                    {"id_document": "id"},
                    {"ddate": "ddate"},
                    {"id_role":"id_role"},
                    {"id_system_object":"id_system_object"},
                    {"id_privilege":"id_privilege"},
                    {"prefix": "prefix"},
                    {"id_transaction":  "id_transaction"}
                ],
                "compensate": {"method": "delete", "end_point": "role_privilege_data_ledger", "filter": {"id_transaction": "id_transaction"}}
            },
            {
                "Step": 3,
                "method": "put",
                "hide_in_preview": true,
                "end_point": "role_formation_document",
                "filter": "id",
                "fields": {
                    "status": 2
                },
                "compensate": {"method":"put","end_point":"role_formation_document","filter":"id","map":{"status":"status"}}
            }
        ]
    }',
    -- Превью confirm: шаги с "hide_in_preview": true скрываются (контракт: frontend/src/shared/api/actionPipeline/effects.ts).
    '{
    "action":"onDelete",
    "processing":[
        {
            "step": 1,
            "method": "get",
            "hide_in_preview": true,
            "end_point": "role_formation_document",
            "filter": "id",
            "FK": [
                {"id_document": "id"}
            ]
        },
        {
            "step": 2,
            "method": "delete",
            "end_point": "role_privilege_data_ledger",
            "filter": "id_document",
            "compensate": {"method":"post","end_point":"role_privilege_data_ledger"}
        },
        {
            "step": 3,
            "method": "put",
            "hide_in_preview": true,
            "end_point": "role_formation_document",
            "filter": "id",
            "fields": {
                "status": 0
            },
            "compensate": {"method":"put","end_point":"role_formation_document","filter":"id","map":{"status":"status"}}
        }
    ]
    }',
    '{
      "privileges": [
        { "open_list": "true" },
        { "open_item": "true" },
        { "create": "false" },
        { "edit": "false" },
        { "delete": "false" },
        { "accept": "false" },
        { "create_related_documents": "false" }
      ]
    }',
    '',
    '',
    ''
  );
