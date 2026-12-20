import type {MenuItem} from "./types";

/**
 * id_group — id корневой строки группы в system_object.
 * Значения задаются порядком сидов 01..05; это единственное место с числами.
 * При перестановке/добавлении групп менять здесь и в сидах.
 */
export const SYSTEM_GROUP = {
    directories: 1,
    documents: 2,
    reports: 3,
    ledgers: 4,
    about: 5,
} as const;

export const isDocumentEntity = (meta?: MenuItem): boolean =>
    !!meta && !meta.is_group && meta.id_group === SYSTEM_GROUP.documents;

export const isReportEntity = (meta?: MenuItem): boolean =>
    !!meta && !meta.is_group && meta.id_group === SYSTEM_GROUP.reports;

export const isTreeEntity = (meta?: MenuItem): boolean =>
    isDocumentEntity(meta) || isReportEntity(meta);
