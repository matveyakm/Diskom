# ms_document_link

Технический сервис прямых связей между документами. Не бизнес-сущность, в меню не показывается.

## Модель

Одна строка — одно прямое ребро `parent → child`.

- Источник истины для основания — `id_basis/endpoint_basis` в самом документе.
- Этот сервис — долговечный индекс для дерева и будущих запросов; его можно пересобрать.

## API

| Метод | Путь | Назначение |
|---|---|---|
| POST | `/api/document_link` | создать/обновить одно ребро |
| POST | `/api/document_link/batch` | пачка рёбер (для outbox) |
| DELETE | `/api/document_link?child_endpoint=&child_id=` | удалить ребро |
| GET | `/api/document_link?parent_endpoint=&parent_id=` | прямые дети |
| GET | `/api/document_link?child_endpoint=&child_id=` | прямой родитель |
| GET | `/api/document_link/component?endpoint=&id=` | вся компонента: вычисленный корень + edges |

## Ограничения

- `endpoint` валидируется регуляркой.
- `parent_id`/`child_id` > 0.
- Документ не может быть своим родителем.
- Upsert идемпотентен по `(child_endpoint, child_id)`.
- Компонента ищется рекурсивным CTE, циклы не зацикливают запрос.
