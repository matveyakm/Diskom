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
    context?: Record<string, unknown>;
}

// Интерпретатор пайплайна живёт в ms_system_saga_orchestrator: контекст
// обновляется между шагами (GET-merge, FK, applyDefaults), поэтому заранее
// резолвить список запросов на фронте нельзя. Шлём сырой конфиг одним POST,
// оркестратор сам ведёт журнал и компенсирует при падении шага.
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

    console.log(`[actionPipeline] ${actionName}: ${steps.length} steps -> POST /api/saga`);
    const result = await api.post<SagaResult>("/api/saga", {
        kind: actionName,
        payload: item,
        fields,
        steps,
        document_endpoint: documentEndpoint ?? "",
        system_object_id: systemObjectId ?? item.id_system_object ?? null,
    });

    if (result.status !== "completed") {
        throw new Error(result.error || `Saga ${result.status}`);
    }
    // Финальный контекст используется «Сохранить и провести» (id созданной строки).
    return result.context ?? item;
};
