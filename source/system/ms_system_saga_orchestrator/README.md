# ms_system_saga_orchestrator

Технический сервис-оркестратор Saga (задача №4 практики). Не бизнес-сущность, в меню не показывается.
Категория исходников — `source/system/`.

**Статус: фаза Б (ядро).** Оркестратор исполняет пайплайн, ведёт журнал,
компенсирует уже выполненные шаги при падении и подхватывает `running`-саги
после рестарта. Фронт пока ходит по-старому (фаза В).

## Схема

DDL — только `dbshell/db.sh` (правило P-07, без AutoMigrate в Go):

- `public.saga` — одна строка на пайплайн (`saga_id UNIQUE`, `kind`, `status`, `payload`, `error`);
- `public.saga_step` — шаги, их ответы, `compensate`, статус и число попыток.

## Почему не `shared/app`

Осознанный one-off, как `ms_system_document_link`: у оркестратора свой контракт
(`/api/saga`), а не generic CRUD. Используются только `shared/config` и `shared/sys`;
вся связка вынесена в `sagaapi.Run()`, `main.go` — 7 строк, HTTP-слой живёт в `sagaapi/`.

## Адреса

- postgres `172.25.0.113:5434`, api `172.25.0.114:8443`.
- Наружу через Traefik: `PathPrefix(/api/saga)`.
- Шаги уходят во внутреннюю сеть по `SERVICE_URL_TEMPLATE=http://api_ms_{ref}:8443`.

## API

| Метод | Путь | Назначение |
|---|---|---|
| POST | `/api/saga` | принять `{saga_id, kind, payload, steps[]}`, выполнить, вернуть статус |
| GET | `/api/saga?id=` | журнал саги |
| GET | `/health` | живость сервиса |
