# ms_system_saga_orchestrator

Технический сервис-оркестратор Saga (задача №4 практики). Не бизнес-сущность, в меню не показывается.
Категория исходников — `source/system/`.

**Статус: реализовано (фазы А–Г), фронт ходит через `POST /api/saga`.**

Оркестратор исполняет пайплайн (`on_save_new`/`on_save_edit`/`on_acceptance`/`on_delete`)
по JSON-конфигу шагов: обновляет контекст между шагами (GET-merge, `FK`,
`applyDefaults`), ведёт журнал в своей БД, при падении шага компенсирует уже
выполненные шаги и подхватывает `running`-саги после рестарта (one-shot recovery).
Поведение — в данных: новая сущность = конфиг + `compensate` в шагах, без кода.

Подробное описание (семантика, компенсации, идемпотентность, риски п. 5 манифеста,
осознанные исключения инварианта) — `devlog/implementation/saga.md`.

## Схема

DDL — только `dbshell/db.sh` (правило P-07, без AutoMigrate в Go):

- `public.saga` — одна строка на пайплайн (`saga_id UNIQUE`, `kind`, `status`,
  `payload`, `error`, `failure_kind`, `failed_step`, `context`, `claimed_at`);
- `public.saga_step` — шаги, их запросы/ответы, снимок `before`, `compensate`,
  статус и число попыток; уникальность `(saga_id, step_no)`.

Статусы саги: `running | completed | compensated | failed`. `failure_kind`:
`rejected` (сервис вернул ошибку), `unavailable` (не ответил), `recovery`
(прервано перезапуском оркестратора); возвращается и в `POST`, и в `GET`.

## Почему не `shared/app`

Осознанный one-off, как `ms_system_document_link`: у оркестратора свой контракт
(`/api/saga`), а не generic CRUD. Используются только `shared/config` и `shared/sys`;
вся связка вынесена в `sagaapi.Run()`, `main.go` — 7 строк, HTTP-слой живёт в `sagaapi/`.

## Адреса

- postgres `172.25.0.119:5434`, api `172.25.0.120:8443`.
- Наружу через Traefik: `PathPrefix(/api/saga)`.
- Шаги уходят во внутреннюю сеть по `SERVICE_URL_TEMPLATE=http://api_ms_{ref}:8443`
  (для `end_point == "document"` сервис берётся из `document_endpoint`).

## API

| Метод | Путь | Назначение |
|---|---|---|
| POST | `/api/saga` | принять `{saga_id?, kind, payload, fields, steps[], document_endpoint, system_object_id}`, выполнить синхронно, вернуть `SagaResult` |
| GET | `/api/saga?id=` | журнал саги (`404` — нет саги, `500` — сбой БД), включая `failure_kind` |
| GET | `/health` | живость сервиса |

Идемпотентность: повторный `POST` с тем же `saga_id` не исполняется и возвращает
прежний результат. Тело любого POST-шага получает `id_transaction = saga_id`;
приёмники (`shared/controller/idempotency.go`, env `IDEMPOTENCY_COLUMN=id_transaction`)
на повтор с тем же ключом отдают существующую строку (`200`) вместо дубля (`201`).
Компенсация упавшего POST — `DELETE` по `filter: {"id_transaction":"id_transaction"}`.

## Хранение журнала

`completed`/`compensated` саги хранятся `SAGA_RETENTION_HOURS` часов (по умолчанию
1; пусто = 1, неположительное/кривое значение — fatal при старте) и затем
удаляются вместе с `saga_step` (проход при старте и раз в 10 минут, батчи по
1000, `FOR UPDATE SKIP LOCKED`, лог `[saga-cleanup] removed=N`). Саги в `running`
(нужны исполнению/recovery) и `failed` (нужны для разбора и ручного повтора
отката) не удаляются никогда. Отдельного ручного endpoint'а очистки нет.

## Ограничения

- Recovery — один проход через 5 с после старта (`claimRunning(10)`), без
  периодики (S-06 отложен); саги, зависшие без рестарта, сами не подберутся.
- `failed` не ретраится автоматически; ручного endpoint'а повтора компенсации
  пока нет (журнал остаётся в БД для разбора).
- Общий таймаут саги 2 мин, шаг 2 с; ответ шага режется 64 КБ (S-11).
- Гарантия eventual «в итоге все или ничего», не ACID; 2PC/XA и outbox не используются.
- Централизованный узел по п. 5 манифеста: недоступность блокирует пайплайны
  сохранения/проведения/удаления (чтение напрямую работает); оценка и «как чинить» —
  в `devlog/implementation/saga.md` §7.
