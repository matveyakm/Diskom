import { api } from "@/shared/api/AxiosClient";
import { FormField } from "@/entities/document/types";
import type { ProcessingStep } from "./effects";
import { buildDeleteQuery, buildPutQuery, resolveValue } from "./effects";

export type { PipelineEffect, PipelineEffectVerb, ProcessingStep } from "./effects";
export { buildDeleteQuery, buildPutQuery, describePipelineEffects, formatPipelineEffect, resolveFilterEntries, resolveValue } from "./effects";

export interface ActionPipelineConfig {
    action: string;
    processing: ProcessingStep[];
}

export const parseActionConfig = (raw: string | Record<string, unknown> | null | undefined): ProcessingStep[] | null => {
    if (!raw || raw === "") return null;
    try {
        const config: ActionPipelineConfig = typeof raw === "string" ? JSON.parse(raw) : (raw as unknown as ActionPipelineConfig);
        return Array.isArray(config.processing) ? config.processing : null;
    } catch {
        return null;
    }
};

// Человекочитаемая причина падения шага для алертов: тело ответа бэка
// (там обычно {"error": "..."}), иначе message.
export const describeActionError = (err: unknown): string => {
    const data = (err as { response?: { data?: unknown } })?.response?.data;
    if (data !== undefined && data !== null) {
        if (typeof data === "object" && "error" in data) {
            const msg = (data as { error: unknown }).error;
            if (typeof msg === "string" && msg) return msg;
        }
        const text = typeof data === "string" ? data : JSON.stringify(data);
        return text.length > 200 ? text.slice(0, 200) + "…" : text;
    }
    if (err instanceof Error && err.message) return err.message;
    return String(err ?? "неизвестная ошибка");
};

interface SagaResult {
    saga_id: string;
    kind: string;
    status: "running" | "completed" | "compensated" | "failed";
    error?: string;
    failed_step?: string;
    failure_kind?: string;
    context?: Record<string, unknown>;
}

export class SagaError extends Error {
    constructor(
        message: string,
        public status: string,
        public failedStep?: string,
        public failureKind?: string,
    ) {
        super(message);
    }
}

// describeSagaError собирает понятное пользователю сообщение: что за сервис
// не сработал и что случилось с уже сделанными изменениями. Имя сервиса — из
// кеша menuData, как у превью последствий.
export const describeSagaError = (
    err: unknown,
    resolveTitle: (endPoint: string) => string,
    head = "Не удалось выполнить операцию",
): string => {
    if (!(err instanceof SagaError)) return `${head}: ${describeActionError(err)}`;
    if (err.failureKind === "recovery") {
        const text = `${head}: операция была прервана перезапуском оркестратора.`;
        if (err.status === "failed") return `${text} Откат выполнен не полностью, проверьте данные.`;
        if (err.status === "compensated") return `${text} Изменения отменены.`;
        return text;
    }
    const name = err.failedStep
        ? (resolveTitle(err.failedStep) || err.failedStep)
        : "неизвестный сервис";
    const reason = err.failureKind === "rejected" ? "вернул ошибку" : "не ответил";
    const text = `${head}: сервис «${name}» ${reason}.`;
    if (err.status === "failed") return `${text} Откат выполнен не полностью, проверьте данные.`;
    if (err.status === "compensated") return `${text} Изменения отменены.`;
    return text;
};

// Интерпретатор пайплайна живёт в ms_system_saga_orchestrator: контекст
// обновляется между шагами (GET-merge, FK, applyDefaults), поэтому заранее
// резолвить список запросов на фронте нельзя. Шлём сырой конфиг одним POST,
// оркестратор сам ведёт журнал и компенсирует при падении шага.

// Одна бизнес-операция = один saga_id. Повторная отправка того же запроса
// (сетевой ретрай, двойной клик) приходит с тем же ключом: UNIQUE(saga_id)
// на оркестраторе вернёт результат прежней саги, а не создаст дубли.
const inFlightSagas = new Map<string, Promise<Record<string, unknown>>>();

const sagaKey = (
    actionName: string,
    item: Record<string, unknown>,
    steps: ProcessingStep[],
    documentEndpoint?: string,
): string => JSON.stringify([actionName, documentEndpoint ?? "", item, steps]);

const runSaga = async (
    actionName: string,
    item: Record<string, unknown>,
    steps: ProcessingStep[],
    fields: FormField[],
    context: Record<string, unknown> | null = null,
): Record<string, unknown> => {
    if (!fields?.length) return item;
    const src = context ?? item;
    const result = { ...item };

    for (const f of fields) {
        const def = f.default;
        if (def === undefined) continue;
        // Readonly fields are backend-owned (e.g. auto-generated numbers):
        // defaults must never write into them, otherwise a numeric default
        // like "id" lands in a string column and breaks Go decoding.
        if (f.readonly) continue;

        const current = result[f.field];
        if (current !== undefined && current !== null && current !== "") continue;

        if (def === "now()") {
            result[f.field] = new Date().toISOString().slice(0, 16);
        } else if (typeof def === "string") {
            result[f.field] = src[def] ?? null;
        } else {
            result[f.field] = def;
        }
    }

    return result;
};

// firstRecordOf достаёт первую запись из ответа: одиночная строка как есть,
// пачка {data: [...]} — нулевой элемент, пустая пачка — undefined (merge и
// FK молча пропускают, вместо падения на конверте).
const firstRecordOf = (response: unknown): Record<string, unknown> | undefined => {
    const unwrapped = (response as Record<string, unknown>)?.data ?? response;
    const inner = Array.isArray(unwrapped)
        ? unwrapped[0]
        : Array.isArray((unwrapped as Record<string, unknown>)?.data)
          ? (unwrapped as { data: Record<string, unknown>[] }).data[0]
          : unwrapped;
    if (inner && typeof inner === "object") {
        return inner as Record<string, unknown>;
    }
    return undefined;
};

const checkConditions = (
    conditions: Record<string, unknown>[] | undefined,
    context: Record<string, unknown>,
): boolean => {
    if (!conditions?.length) return true;
    return conditions.every((cond) => {
        const [key, expected] = Object.entries(cond)[0];
        // eslint-disable-next-line eqeqeq
        return context[key] == expected;
    systemObjectId?: number | null,
    documentEndpoint?: string,
): Promise<Record<string, unknown>> => {
    console.log(`[actionPipeline] ${actionName}: ${steps.length} steps -> POST /api/saga`);
    const result = await api.post<SagaResult>("/api/saga", {
        saga_id: crypto.randomUUID(),
        kind: actionName,
        payload: item,
        fields,
        steps,
        document_endpoint: documentEndpoint ?? "",
        system_object_id: systemObjectId ?? item.id_system_object ?? null,
    });

const buildBody = (
    step: ProcessingStep,
    context: Record<string, unknown>,
): Record<string, unknown> => {
    const body: Record<string, unknown> = {};

    if (Array.isArray(step.map)) {
        for (const mapping of step.map) {
            const [target, source] = Object.entries(mapping)[0];
            body[target] = resolveValue(source, context);
        }
    } else if (step.map && typeof step.map === "object") {
        for (const [target, source] of Object.entries(step.map)) {
            body[target] = resolveValue(source, context);
        }
    } else {
        Object.assign(body, context);
    }

    if (Array.isArray(step.fields)) {
        for (const f of step.fields) {
            const [key, val] = Object.entries(f)[0];
            body[key] = val;
        }
    } else if (step.fields && typeof step.fields === "object") {
        Object.assign(body, step.fields);
    }

    return body;
};

// Пара основания — системные данные, а не поле формы: явный map её не
// перечисляет и терял бы связь при создании «на основании». Через
// resolveValue это не сделать: отсутствующий в контексте ключ он считает
// литералом (конфиги вида {"endpoint_basis": "some_endpoint"}), и обычное
// создание отправило бы в int64-колонку строку "id_basis". Поэтому пару
// добавляем в тело только когда она реально есть в контексте.
const addBasisToBody = (
    body: Record<string, unknown>,
    context: Record<string, unknown>,
): void => {
    const id = Number(context.id_basis);
    const endpoint = typeof context.endpoint_basis === "string"
        ? context.endpoint_basis.trim()
        : "";
    if (!Number.isFinite(id) || id <= 0 || endpoint === "") return;
    body.id_basis = id;
    body.endpoint_basis = endpoint;
};

const executeStep = async (
    step: ProcessingStep,
    context: Record<string, unknown>,
    options?: { injectBasis?: boolean },
): Promise<void> => {
    const method = (step.method || "get").toLowerCase();

    if (!checkConditions(step.conditions, context)) {
        console.log(`[actionPipeline] Step skipped: conditions not met for ${step.end_point}`);
        return;
    }

    const url = `/api/${step.end_point}`;
    const params: Record<string, string> = {};
    // Сколько параметров пришло именно из filter (не из query/map-литералов):
    // шаг, чей filter ни во что не резолвнулся, для get/put/delete
    // пропускается молча (нечего чистить/читать — идемпотентный no-op),
    // а не шлёт запрос с пустым/битым scope. POST не пропускается никогда
    // (создание filter не требует).
    let filterParams = 0;
    const hasFilterSpec =
        (typeof step.filter === "string" && step.filter !== "") ||
        (step.filter !== null &&
            typeof step.filter === "object" &&
            !Array.isArray(step.filter) &&
            Object.keys(step.filter as Record<string, unknown>).length > 0);

    // Строковый фильтр — same-name (?id=<ctx.id>).
    // Пустое/нулевое значение — отсутствие связи (как нулевой FK ниже),
    // а не фильтр: иначе чистка непроведённого падала бы в 400/404.
    if (typeof step.filter === "string" && step.filter !== "") {
        const v = context[step.filter];
        if (v !== undefined && v !== null && v !== "" && v !== 0 && v !== "0") {
            params[step.filter] = String(v);
            filterParams++;
        }
    }

    // Объектный фильтр — переименование (?id=<ctx.id_employee>).
    // Отсутствующий ключ и нулевой FK пропускаются молча (идемпотентный
    // no-op чистки непроведённого — та же семантика, что у map-ключей).
    if (step.filter && typeof step.filter === "object" && !Array.isArray(step.filter)) {
        for (const [target, source] of Object.entries(step.filter as Record<string, unknown>)) {
            if (typeof source === "string") {
                if (!Object.prototype.hasOwnProperty.call(context, source)) continue;
                const v = context[source];
                if (v === null || v === undefined || v === "" || v === 0 || v === "0") continue;
                params[target] = String(v);
                filterParams++;
            } else if (source !== undefined && source !== null) {
                params[target] = String(source);
                filterParams++;
            }
        }
    }

    // Фильтр задан, но ни во что не резолвнулся — шагу нечего делать:
    // GET не должен мержить чужую первую строку, PUT/DELETE — бить
    // с пустым scope (раньше было 400 и рвалась вся цепочка).
    if (hasFilterSpec && filterParams === 0 && (method === "get" || method === "put" || method === "delete")) {
        console.log(`[actionPipeline] Step skipped: filter of ${step.end_point} resolved to nothing`);
        return;
    }

    // DELETE: query строится ещё и из map (target←source из контекста;
    // отсутствующий ключ/нулевой FK пропускаются, литералы идут как есть).
    // PUT/POST map уезжает в тело (там его читает бэкенд).
    // Явные литералы query (не из контекста): например {"status": 2} —
    // static-фильтр, которого нет в форме (провести можно только проведённое,
    // удалить — только своё; движок literals не резолвит).
    if (step.query && typeof step.query === "object" && !Array.isArray(step.query)) {
        for (const [target, value] of Object.entries(step.query as Record<string, unknown>)) {
            if (value === undefined || value === null || value === "") continue;
            params[target] = String(value);
        }
    }
    if (method === "delete" && step.map) {
        const mappings = Array.isArray(step.map) ? step.map : [step.map];
        for (const mapping of mappings) {
            const [target, source] = Object.entries(mapping as Record<string, unknown>)[0];
            if (typeof source === "string") {
                if (!Object.prototype.hasOwnProperty.call(context, source)) continue;
                const v = context[source];
                if (v === null || v === undefined || v === "" || v === 0 || v === "0") continue;
                params[target] = String(v);
            } else if (source !== undefined && source !== null) {
                params[target] = String(source);
            }
        }
    }

    const queryString = Object.keys(params).length
        ? "?" + new URLSearchParams(params).toString()
        : "";

    let response;
    console.log(`[actionPipeline] Step: ${method.toUpperCase()} ${url}${queryString}`);

    try {
        if (method === "get") {
            const fullUrl = `${url}${queryString}`;
            console.log(`[actionPipeline] GET ${fullUrl}`);
            response = await api.get<unknown>(fullUrl);
            console.log(`[actionPipeline] GET response:`, JSON.stringify(response));
            // Первая запись ответа — и одиночная строка, и data[0] пачки
            // (без фильтра бэкенд отдаёт конверт {data, pagination}; сортировка
            // по умолчанию — id DESC, т.е. первой идёт самая новая запись).
            // merge:false — не вливать запись в контекст (нужен только FK:
            // иначе чужая строка затопчет поля формы для следующих шагов).
            const record = firstRecordOf(response);
            console.log(`[actionPipeline] GET record:`, JSON.stringify(record));
            if (record && typeof record === "object" && step.merge !== false) {
                Object.assign(context, record);
                console.log(`[actionPipeline] Context after GET:`, JSON.stringify(context));
            }
        } else if (method === "delete") {
            // Query — единственный рабочий путь: path-style бэкенд не
            // маршрутизирует (падает в заглушку / с тихим 200 — молчаливый
            // no-op вместо удаления). Пустой DELETE — честный 400 с бэка.
            console.log(`[actionPipeline] DELETE ${url}${queryString}`);
            await api.delete(`${url}${queryString}`);
            console.log(`[actionPipeline] DELETE success`);
        } else if (method === "put") {
            // Query — только из filter (map у PUT строит ТЕЛО):
            // объектная форма переименовывает ключ (?id=<ctx.id_employee>).
            const putQuery = buildPutQuery(step, context);
            if (putQuery === "" && step.filter && typeof step.filter === "object") {
                // FK-чистка без цели (id_employee null у непроведённого):
                // чистить нечего, идемпотентный пропуск, а не 400.
                console.log(`[actionPipeline] Step skipped: object filter unresolvable for ${step.end_point}`);
                return;
            }
            const body = buildBody(step, context);
            console.log(`[actionPipeline] PUT ${url}${putQuery} body:`, JSON.stringify(body));
            response = await api.put(`${url}${putQuery}`, body);
            console.log(`[actionPipeline] PUT response:`, JSON.stringify(response));
        } else {
            const body = buildBody(step, context);
            // Пара основания нужна только в POST создания самого документа;
            // шаги записи в регистры/справочники её не получают.
            if (method === "post" && options?.injectBasis) {
                addBasisToBody(body, context);
            }
            console.log(`[actionPipeline] ${method.toUpperCase()} ${url}${queryString} body:`, JSON.stringify(body));
            if (method === "post") response = await api.post(`${url}${queryString}`, body);
            if (method === "put") response = await api.put(`${url}${queryString}`, body);
            console.log(`[actionPipeline] ${method.toUpperCase()} response:`, JSON.stringify(response));
        }
    } catch (err) {
        console.error(`[actionPipeline] Error in step ${step.end_point}:`, err);
        throw err;
    }

    const responseData = firstRecordOf(response);
    if (step.FK && Array.isArray(step.FK) && responseData) {
        console.log(`[actionPipeline] FK mapping from response:`, JSON.stringify(responseData));
        for (const fkMap of step.FK) {
            const [ctxField, respField] = Object.entries(fkMap)[0];
            const respRecord = responseData as Record<string, unknown>;
            if (respRecord[respField] !== undefined) {
                (context as Record<string, unknown>)[ctxField] = respRecord[respField];
                console.log(`[actionPipeline] FK: context.${ctxField} = ${respRecord[respField]}`);
            }
        }
    }
    if (result.status !== "completed") {
        throw new SagaError(result.error || "Saga failed", result.status, result.failed_step, result.failure_kind);
    }
    // Финальный контекст используется «Сохранить и провести» (id созданной строки).
    return result.context ?? item;
};

export const processAction = async (
    actionName: string,
    item: Record<string, unknown>,
    pipelineConfigStr: string | null | undefined,
    fields: FormField[],
    systemObjectId?: number | null,
    documentEndpoint?: string,
): Promise<Record<string, unknown>> => {
    const steps = parseActionConfig(pipelineConfigStr);
    if (!steps?.length) return item;

    // Пока операция в полёте, повторный вызов с теми же данными получает
    // её же промис, а не вторую сагу с новым saga_id.
    const key = sagaKey(actionName, item, steps, documentEndpoint);
    const running = inFlightSagas.get(key);
    if (running) return running;

    const context: Record<string, unknown> = {
        ...applyDefaults(item, fields),
        id_system_object: systemObjectId ?? item.id_system_object ?? null,
    };

    console.log(`[actionPipeline] Initial context:`, JSON.stringify(context));

    const sorted = [...steps].sort(
        (a, b) => (a.Step ?? a.step ?? 0) - (b.Step ?? b.step ?? 0),
    );

    for (const step of sorted) {
        console.log(`[actionPipeline] Executing step ${step.Step ?? step.step}: ${step.end_point}`);
        // Пара основания пробрасывается только в шаг создания своего
        // документа (end_point совпадает с ref): у регистров таких колонок нет.
        const injectBasis =
            actionName === "onSaveNew" &&
            !!documentEndpoint &&
            step.end_point === documentEndpoint;
        await executeStep(step, context, {injectBasis});
        const updated = applyDefaults(context as Record<string, unknown>, fields, context);
        Object.assign(context, updated);
        console.log(`[actionPipeline] Context after step:`, JSON.stringify(context));
    const task = runSaga(actionName, item, steps, fields, systemObjectId, documentEndpoint);
    inFlightSagas.set(key, task);
    try {
        return await task;
    } finally {
        inFlightSagas.delete(key);
    }
};
