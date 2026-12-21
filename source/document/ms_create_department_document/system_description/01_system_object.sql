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
    'Регистрация отдела',
    'Регистрация отдела',
    1,
    0,
    'ПО-',
    1,
    FALSE,
    2,
    'create_department_document',
    1,
    'document.png',
    '{
      "columns": [
        { "field": "status", "label": "Статус", "type": "status", "hidden": false },
        { "field": "ddate", "label": "Дата", "hidden": false },
        { "field": "dnumber", "label": "Номер", "hidden": false },
        { "field": "note", "label": "Примечание", "hidden": false },
        { "field": "name", "label": "Название", "hidden": false }
      ]
    }',
    'Журнал документов создание отдела',
    'Документ создания отдела',
    '{
      "fields": [
        { "field": "id", "label": "", "hidden": true, "required": false },
        { "field": "ddate", "label": "Дата", "hidden": false, "required": true, "default": "now()" },
        { "field": "dnumber", "readonly": true, "label": "Номер", "hidden": false, "required": true },
        { "field": "name", "label": "Название (именительный)", "hidden": false, "required": false, "default": "" },
        { "field": "name_genitive", "label": "Родительный (кого? чего?)", "hidden": false, "required": false, "default": "" },
        { "field": "name_dative", "label": "Дательный (кому? чему?)", "hidden": false, "required": false, "default": "" },
        { "field": "name_accusative", "label": "Винительный (кого? что?)", "hidden": false, "required": false, "default": "" },
        { "field": "name_instrumental", "label": "Творительный (кем? чем?)", "hidden": false, "required": false, "default": "" },
        { "field": "name_prepositional", "label": "Предложный (о ком? о чём?)", "hidden": false, "required": false, "default": "" },
        { "field": "note", "label": "Примечание", "hidden": false, "required": false, "default": "" },
        { "field": "id_user", "label": "", "hidden": true, "required": false, "default": 1 },
        { "field": "id_basis", "label": "", "hidden": true, "required": false, "default": 0 },
        { "field": "prefix", "label": "", "hidden": true, "required": false, "default": 0 }
      ]
    }',
    '{
        "action": "onSaveNew",
        "processing":
        [
            {
                "Step": 1,
                "method": "post",
                "end_point": "create_department_document",
                "fields":
                [
                    {"status": 1}
                ],
                "FK":
                [
                    {"id": "id"}
                ],
                "compensate": {"method": "delete", "end_point": "create_department_document", "filter": {"id_transaction": "id_transaction"}}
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
                "end_point": "create_department_document",
                "filter": "id",
                "conditions": [
                    {"status": 1}
                ],
                "fields":
                [
                    {"status": 1}
                ],
                "compensate": {"method":"put","end_point":"create_department_document","filter":"id","map":{"status":"status"}}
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
                "end_point": "create_department_document",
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
                    {"name":"name"},
                    {"name_genitive":"name_genitive"},
                    {"name_dative":"name_dative"},
                    {"name_accusative":"name_accusative"},
                    {"name_instrumental":"name_instrumental"},
                    {"name_prepositional":"name_prepositional"},
                    {"note":"note"},
                    {"prefix":"prefix"},
                    {"id_transaction":"id_transaction"}
                ]
            },
            {
                "Step": 2,
                "method": "post",
                "end_point": "department_directory",
                "map": [
                    {"description": "note"},
                    {"prefix":"prefix"},
                    {"status": 1},
                    {"id_basis": "id"},
                    {"endpoint_basis": "create_department_document"},
                    {"name": "name"},
                    {"name_genitive": "name_genitive"},
                    {"name_dative": "name_dative"},
                    {"name_accusative": "name_accusative"},
                    {"name_instrumental": "name_instrumental"},
                    {"name_prepositional": "name_prepositional"}
                ],
                "FK": [
                    {"id_department": "id"}
                ],
                "compensate": {"method": "delete", "end_point": "department_directory", "filter": {"id_transaction": "id_transaction"}}
            },
            {
                "Step": 3,
                "method": "post",
                "end_point": "department_data_ledger",
                "map": [
                    {"balance":           1},
                    {"id_document":      "id"},
                    {"ddate":            "ddate"},
                    {"id_department":    "id_department"},
                    {"id_organization":  "id_organization"},
                    {"id_employee":      "id_employee"},
                    {"job_title":        "job_title"},
                    {"name":             "name"},
                    {"name_genitive": "name_genitive"},
                    {"name_dative": "name_dative"},
                    {"name_accusative": "name_accusative"},
                    {"name_instrumental": "name_instrumental"},
                    {"name_prepositional": "name_prepositional"},
                    {"prefix":           "prefix"},
                    {"id_transaction":   "id_transaction"}
                ],
                "compensate": {"method": "delete", "end_point": "department_data_ledger", "filter": {"id_transaction": "id_transaction"}}
            },
            {
                "Step": 4,
                "method": "put",
                "hide_in_preview": true,
                "end_point": "create_department_document",
                "filter": "id",
                "fields": {
                    "status": 2
                },
                "compensate": {"method":"put","end_point":"create_department_document","filter":"id","map":{"status":"status"}}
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
            "end_point": "create_department_document",
            "filter": "id"
        },
        {
            "step": 2,
            "method": "delete",
            "end_point": "department_data_ledger",
            "filter": {"id_document": "id"},
            "compensate": {"method":"post","end_point":"department_data_ledger"}
        },
        {
            "step": 3,
            "method": "put",
            "end_point": "department_directory",
            "filter": {"id": "id_department"},
            "map": [
                {"status": 0}
            ],
            "compensate": {"method":"put","end_point":"department_directory","filter":{"id":"id_department"},"map":{"status":"status"}}
        },
        {
            "step": 4,
            "method": "put",
            "hide_in_preview": true,
            "end_point": "create_department_document",
            "filter": "id",
            "fields": {
                "status": 0
            },
            "compensate": {"method":"put","end_point":"create_department_document","filter":"id","map":{"status":"status"}}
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