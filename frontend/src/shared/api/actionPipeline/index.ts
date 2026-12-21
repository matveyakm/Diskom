import { api } from "@/shared/api/AxiosClient";
import { FormField } from "@/entities/document/types";
import type { ProcessingStep } from "./effects";

export type { PipelineEffect, PipelineEffectVerb, ProcessingStep } from "./effects";
export { describePipelineEffects, formatPipelineEffect } from "./effects";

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

    const task = runSaga(actionName, item, steps, fields, systemObjectId, documentEndpoint);
    inFlightSagas.set(key, task);
    try {
        return await task;
    } finally {
        inFlightSagas.delete(key);
    }
};
