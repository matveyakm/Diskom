import {useMemo, useState} from "react";
import type {ReactNode} from "react";
import {useQuery, useQueryClient} from "@tanstack/react-query";
import styles from "./TableModal.module.scss";
import {TableModalProps} from "./types";
import type {BasisLink} from "@/shared/DataTable/types";
import {api} from "@/shared/api/AxiosClient";
import {formatDocumentLabel} from "@/shared/DataTable/documentLabel";
import {FormField} from "@/entities/document/types";
import {resolveBlockRenderer} from "./blocks/blockRegistry";
import {getRowValue} from "./utils";
import {useDocumentForm} from "./useDocumentForm";
import {useSaveDocument} from "./useSaveDocument";
import {describePipelineEffects, formatPipelineEffect, parseActionConfig, describeSagaError} from "@/shared/api/actionPipeline";
import type {MenuItem} from "@/shared/api/fetchMenuData/types";
import type {PipelineEffect} from "@/shared/api/actionPipeline";
import {useDeleteDocument} from "./useDeleteDocument";
import {useAcceptDocument} from "./useAcceptDocument";
import {FieldRow} from "./FieldRow";
import {ConfirmDialog} from "@/shared/ui/ConfirmDialog";
import {PrintModal} from "@/shared/DataTable/ui/PrintModal";
import {TableRow} from "@/shared/DataTable/types";
import Edit from "@/assets/icons/edit.svg?react";
import Print from "@/assets/icons/printer.svg?react";
import Tree from "@/assets/icons/account_tree.svg?react";
import Delete from "@/assets/icons/delete.svg?react";
import Check from "@/assets/icons/check.svg?react";

type DialogState =
    | { type: "confirm"; title: string; message: ReactNode; onConfirm: () => void }
    | { type: "alert"; title: string; message: ReactNode }
    | null;

const httpStatusOf = (error: unknown): number | undefined =>
    (error as {response?: {status?: number}} | null)?.response?.status;

// Превью последствий пайплайна: выводится из конфига (поведение — в данных).
// Имена сущностей — из кеша menuData (table_title → name → сырой end_point,
// fail-open, новых запросов нет). Пустой конфиг → пустой список, вызывающий
// показывает плоский текст как раньше.
const usePipelinePreview = (rawConfig: string | null | undefined) => {
    const queryClient = useQueryClient();
    return useMemo(() => {
        const steps = parseActionConfig(rawConfig);
        if (!steps?.length) return [];
        const menuData = queryClient.getQueryData<MenuItem[]>(["menuData"]);
        return describePipelineEffects(steps, (endPoint) => {
            const item = menuData?.find(i => i.ref === endPoint);
            return item?.table_title || item?.name || endPoint;
        });
    }, [queryClient, rawConfig]);
};

const pipelineMessage = (question: string, consequences: string, effects: PipelineEffect[]): ReactNode =>
    effects.length === 0
        ? question
        : (
            <>
                <div>{question} {consequences}</div>
                <ul>
                    {effects.map((e, i) => (
                        <li key={`${e.endPoint}-${i}`}>{formatPipelineEffect(e)}</li>
                    ))}
                </ul>
            </>
        );

const TableModal = <T extends TableRow = TableRow>({selectedRow, onClose, docName, fields, blocks, mode, tableMeta, onSavedRow, basis, onOpenDocument, onOpenTree, canOpenTree, onRootCreated}: TableModalProps<T>) => {
    const queryClient = useQueryClient();
    const resolveEndPointName = (endPoint: string): string => {
        const menuData = queryClient.getQueryData<MenuItem[]>(["menuData"]);
        const item = menuData?.find(i => i.ref === endPoint);
        return item?.table_title || item?.name || endPoint;
    };
    const [dialog, setDialog] = useState<DialogState>(null);
    const [printOpen, setPrintOpen] = useState(false);

    const visibleFields = fields.filter(f => !f.hidden);
    const itemName = tableMeta?.item_title;

    // Основание: в create — переданная связь, в edit — пара из самой строки.
    const rowBasisId = Number(getRowValue(selectedRow, "id_basis") ?? 0);
    const rowBasisEndpoint = String(getRowValue(selectedRow, "endpoint_basis") ?? "").trim();
    const existingBasis: BasisLink | undefined =
        mode !== "create" && rowBasisId > 0 && rowBasisEndpoint !== ""
            ? {id: rowBasisId, endpoint: rowBasisEndpoint, label: ""}
            : undefined;
    const activeBasis = mode === "create" ? basis : existingBasis;

    const menuData = queryClient.getQueryData<MenuItem[]>(["menuData"]);
    const basisMeta = activeBasis && mode !== "create"
        ? menuData?.find(item => item.ref === activeBasis.endpoint)
        : undefined;

    const basisQuery = useQuery({
        queryKey: ["basisDocument", activeBasis?.endpoint ?? "", activeBasis?.id ?? 0],
        queryFn: () => api.get<Record<string, unknown>>(`/api/${activeBasis!.endpoint}`, {
            params: {id: String(activeBasis!.id)},
        }),
        enabled: mode !== "create" && !!activeBasis,
        retry: false,
    });
    const basisViewLabel = basisQuery.data
        ? formatDocumentLabel(basisMeta, basisQuery.data)
        : "";
    const basisNotFound = basisQuery.isError && httpStatusOf(basisQuery.error) === 404;
    const basisLoadError = basisQuery.isError && !basisNotFound;

    // Группировка для отображения. Вся логика (валидация, сбор payload,
    // дефолты, пайплайны) по-прежнему работает с плоским visibleFields выше —
    // блоки меняют только раскладку.
    const visibleByName = useMemo(() => new Map(visibleFields.map(f => [f.field, f])), [visibleFields]);
    const visibleBlocks = useMemo(
        () => (blocks ?? [])
            .map(b => {
                const fields = b.fields.filter(name => visibleByName.has(name));
                const rows = b.rows
                    ?.map(r => ({...r, fields: r.fields.filter(name => visibleByName.has(name))}))
                    .filter(r => r.fields.length > 0);
                return {...b, fields, rows: rows && rows.length > 0 ? rows : undefined};
            })
            .filter(b => {
                if (b.fields.length === 0) return false;
                if (b.tag && !resolveBlockRenderer(b.tag)) {
                    console.warn(`[form] блок "${b.title}": неизвестный тег "${b.tag}", обычный рендер`);
                }
                return true;
            }),
        [blocks, visibleByName],
    );
    const groupedNames = useMemo(() => new Set(visibleBlocks.flatMap(b => b.fields)), [visibleBlocks]);
    const ungroupedFields = useMemo(
        () => visibleFields.filter(f => !groupedNames.has(f.field)),
        [visibleFields, groupedNames],
    );

    const acceptanceEffects = usePipelinePreview(tableMeta?.on_acceptance);
    const deleteEffects = usePipelinePreview(tableMeta?.on_delete);
    const acceptanceMessage = pipelineMessage(
        "Провести документ?", "Последствия проведения:", acceptanceEffects,
    );
    const deleteMessage = pipelineMessage(
        "Вы уверены, что хотите удалить эту запись?", "Последствия удаления:", deleteEffects,
    );

    const renderField = (field: FormField) => (
        <div
            key={field.field}
            className={`${styles.fieldWrapper} ${styles.viewMode} ${errors[field.field] ? styles.fieldError : ""}`}
        >
            <FieldRow
                field={field}
                value={getRowValue(selectedRow, field.field)}
                isEditing={isEditing}
                error={errors[field.field]}
                serviceRef={docName}
                docId={selectedRow?.id}
            />
        </div>
    );

    const showConfirm = (message: ReactNode, onConfirm: () => void) => {
        setDialog({type: "confirm", title: "Подтверждение", message, onConfirm});
    };

    const showAlert = (message: ReactNode) => {
        setDialog({type: "alert", title: "Ошибка", message});
    };

    const closeDialog = () => setDialog(null);

    const {mutate: saveRow, mutateAsync: saveRowAsync, isPending} = useSaveDocument({
        docName, mode, visibleFields, tableMeta,
    });

    const {mutate: deleteRow, isPending: isDeleting} = useDeleteDocument<T>({
        docName, selectedRow, tableMeta,
        onSuccess: onClose,
        onError: (err) => showAlert(describeSagaError(err, resolveEndPointName, "Не удалось удалить запись")),
    });

    const {mutate: acceptRow, mutateAsync: acceptRowAsync, isPending: isAccepting} = useAcceptDocument<T>({
        docName, selectedRow, fields, tableMeta,
    });

    const {errors, setErrors, isEditing, setIsEditing, handleSubmit} = useDocumentForm<T>({
        visibleFields, mode, selectedRow,
        onSave: (payload, action) => {
            if (action === "saveAccept") {
                showConfirm(acceptanceMessage, () => {
                    void handleSaveAndAccept(payload);
                });
            } else {
                handleSave(payload);
            }
        },
    });

    // После сохранения — просмотр записанной строки вместо закрытия модалки:
    // серверное эхо (id, dnumber, дефолты) честнее формы. Родитель переключает
    // модалку на эту строку; без обработчика — старое поведение (закрыть).
    const showSavedRow = (saved: Record<string, unknown>) => {
        setErrors({});
        setIsEditing(false);
        if (onSavedRow && saved != null && typeof saved === "object") {
            onSavedRow(saved as unknown as T);
        } else {
            onClose();
        }
    };

    // Пара основания добавляется только при создании «на основании».
    const withBasis = (payload: Record<string, unknown>): Record<string, unknown> | null => {
        if (mode !== "create" || !basis) return payload;
        const id = Number(basis.id);
        if (!Number.isFinite(id) || id <= 0 || !basis.endpoint) {
            showAlert("Не удалось определить основание документа.");
            return null;
        }
        return {...payload, id_basis: id, endpoint_basis: basis.endpoint};
    };

    const handleSave = (payload: Record<string, unknown>) => {
        const body = withBasis(payload);
        if (!body) return;
        saveRow(body, {
            onSuccess: (saved) => {
                const row = (saved ?? {}) as Record<string, unknown>;
                // Создание без основания = корень нового дерева: предлагаем имя.
                if (mode === "create" && !basis) {
                    onRootCreated?.(row as unknown as T);
                }
                showSavedRow(row);
            },
            onError: (err) => showAlert(describeSagaError(err, resolveEndPointName, "Не удалось сохранить изменения")),
        });
    };

    const handleSaveAndAccept = async (payload: Record<string, unknown>) => {
        const body = withBasis(payload);
        if (!body) return;
        let saved: Record<string, unknown>;
        try {
            saved = await saveRowAsync(body);
        } catch (err) {
            showAlert(describeSagaError(err, resolveEndPointName, "Не удалось сохранить изменения"));
            return;
        }
        const savedId = saved.id ?? (selectedRow as TableRow | null)?.id;
        if (savedId == null) {
            showAlert("Документ сохранён, но провести не удалось: нет ID записи.");
            return;
        }
        const rowForAccept = {
            ...((selectedRow ?? {}) as Record<string, unknown>),
            ...saved,
            id: savedId,
        } as unknown as T;
        try {
            await acceptRowAsync(rowForAccept);
        } catch (err) {
            showAlert(describeSagaError(err, resolveEndPointName, "Документ сохранён, но провести не удалось"));
            return;
        }
        // Проведение ставит status 2 (терминальный шаг всех on_acceptance) —
        // показываем проведённый документ, а не табличку.
        const accepted = {...rowForAccept, status: 2} as unknown as Record<string, unknown>;
        if (mode === "create" && !basis) {
            onRootCreated?.(accepted as unknown as T);
        }
        showSavedRow(accepted);
    };

    const handleCancel = () => {
        setErrors({});
        if (mode === "create") {
            onClose();
        } else {
            setIsEditing(false);
        }
    };

    const handleDelete = () => {
        showConfirm(deleteMessage, () => {
            deleteRow();
        });
    };

    const handleAccept = () => {
        showConfirm(acceptanceMessage, () => {
            acceptRow(undefined, {
                onSuccess: () => {
                    if (selectedRow && onSavedRow) {
                        showSavedRow({...selectedRow, status: 2} as unknown as Record<string, unknown>);
                    } else {
                        onClose();
                    }
                },
                onError: (err) => showAlert(describeSagaError(err, resolveEndPointName, "Не удалось провести документ")),
            });
        });
    };

    const isBusy = isPending || isAccepting;

    // Кнопка "Провести" — только если проведение сконфигурировано:
    // иначе клик уходил во fallback и молча ставил status=2 где попало.
    const hasAcceptancePipeline = (parseActionConfig(tableMeta?.on_acceptance)?.length ?? 0) > 0;
    const canAccept =
        Number((selectedRow as unknown as Record<string, unknown>)?.status) === 1 &&
        hasAcceptancePipeline;
    // "Сохранить и провести": в создании — по наличию конфига (статуса ещё нет),
    // в правке — по тем же правилам, что у "Провести". Где проводить нечего
    // (справочники, dismissal) — кнопки нет, чтобы не портить данные.
    const showSaveAccept = mode === "create" ? hasAcceptancePipeline : canAccept;

    // Печать — там же, где проведение (документы/отчёты): у справочников
    // и регистров проводить нечего и печатать нечего. Отдельного флага нет —
    // capability выводится из того же конфига, без веток по типу сущности.
    // (У сущностей без шаблона печати кнопка тоже прячется — вместе с пайплайном.)
    const canPrint = hasAcceptancePipeline;

    return (
        <>
            <div className={styles.overlay} onClick={onClose}/>
            <div className={styles.modal}>
                <header className={styles.header}>
                    <div className={styles.titleInfo}>
                        <h3 className={styles.heading}>
                            {mode === "create" ? `Создание: ${itemName}` : itemName}
                        </h3>
                    </div>
                    <button className={styles.closeX} onClick={onClose} aria-label="Закрыть">
                        ✕
                    </button>
                </header>

                {activeBasis && (
                    <div className={styles.basisLine}>
                        <span className={styles.basisCaption}>
                            {mode === "create" ? "Создаётся на основании:" : "Основание:"}
                        </span>
                        {mode === "create" ? (
                            <span className={styles.basisValue}>{basis?.label}</span>
                        ) : basisQuery.isFetching ? (
                            <span className={styles.basisValue}>загрузка…</span>
                        ) : basisLoadError ? (
                            <span className={styles.basisMissing}>
                                не удалось загрузить: {activeBasis.endpoint} #{activeBasis.id}{" "}
                                <button type="button" className={styles.basisLink}
                                        onClick={() => void basisQuery.refetch()}>
                                    повторить
                                </button>
                            </span>
                        ) : basisNotFound ? (
                            <span className={styles.basisMissing}>
                                не найдено: {activeBasis.endpoint} #{activeBasis.id}
                            </span>
                        ) : onOpenDocument ? (
                            <button type="button" className={styles.basisLink}
                                    onClick={() => onOpenDocument(activeBasis.endpoint, activeBasis.id)}>
                                {basisViewLabel}
                            </button>
                        ) : (
                            <span className={styles.basisValue}>{basisViewLabel}</span>
                        )}
                    </div>
                )}

                {!isEditing && mode === "edit" && (
                    <div className={styles.toolbar}>
                        {canAccept && (
                            <button type="button" onClick={handleAccept} className={styles.acceptBtn}
                                    disabled={isAccepting}>
                                <div className={styles.icon}><Check/></div>
                                {isAccepting ? "Проведение..." : "Провести"}
                            </button>
                        )}
                        <button type="button" onClick={() => setIsEditing(true)} className={styles.actionBtn}>
                            <div className={styles.icon}><Edit/></div> Редактировать
                        </button>
                        <button type="button" onClick={handleDelete} className={styles.deleteBtn} disabled={isDeleting}>
                            <div className={styles.icon}><Delete/></div> {isDeleting ? "Удаление..." : "Удалить"}
                        </button>
                        {canPrint && (
                            <button type="button" className={styles.actionBtn} onClick={() => setPrintOpen(true)}>
                                <div className={styles.icon}><Print/></div> Печать
                            </button>
                        )}
                        {canOpenTree && onOpenTree && (
                            <button type="button" className={styles.actionBtn} onClick={onOpenTree}>
                                <div className={styles.icon}><Tree/></div> Дерево
                            </button>
                        )}
                    </div>
                )}

                <div className={styles.content}>
                    <form id="modal-form" className={styles.formContainer} onSubmit={handleSubmit}>
                        <div className={styles.fieldsStack}>
                            {ungroupedFields.map(renderField)}
                            {visibleBlocks.map((block, blockIdx) => {
                                const Renderer = resolveBlockRenderer(block.tag);
                                const blockKey = block.id ?? `${block.title}-${blockIdx}`;
                                if (!Renderer) {
                                    return (
                                        <section key={blockKey} className={styles.blockSection}>
                                            <h4 className={styles.blockTitle}>{block.title}</h4>
                                            {block.fields.map(name => renderField(visibleByName.get(name)!))}
                                        </section>
                                    );
                                }
                                return (
                                    <section key={blockKey} className={styles.blockSection}>
                                        <h4 className={styles.blockTitle}>{block.title}</h4>
                        <Renderer
                            block={block}
                            fields={block.fields.map(name => visibleByName.get(name)!)}
                            getValue={name => getRowValue(selectedRow, name)}
                            isEditing={isEditing}
                            errors={errors}
                            serviceRef={docName}
                            docId={selectedRow?.id}
                        />
                                    </section>
                                );
                            })}
                        </div>

                        {isEditing && (
                            <div className={styles.formFooter}>
                                <button type="button" onClick={handleCancel} className={styles.cancelBtn}
                                        disabled={isBusy}>
                                    Отмена
                                </button>
                                <button type="submit" className={styles.saveBtn} disabled={isBusy}>
                                    {isPending ? "Сохранение..." : "Сохранить"}
                                </button>
                                {showSaveAccept && (
                                    <button type="submit" data-action="saveAccept" className={styles.saveBtn}
                                            disabled={isBusy}>
                                        {isAccepting ? "Проведение..." : isPending ? "Сохранение..." : "Сохранить и провести"}
                                    </button>
                                )}
                            </div>
                        )}
                    </form>
                </div>
            </div>

            {printOpen && selectedRow != null && (
                <PrintModal
                    docName={docName}
                    rowId={selectedRow.id}
                    docTitle={`${itemName ?? docName} ${getRowValue(selectedRow, "dnumber") ?? ""}`.trim()}
                    onClose={() => setPrintOpen(false)}
                />
            )}

            {dialog && (
                <ConfirmDialog
                    open
                    title={dialog.title}
                    message={dialog.message}
                    confirmText={dialog.type === "alert" ? "ОК" : "Да"}
                    hideCancel={dialog.type === "alert"}
                    onConfirm={() => {
                        if (dialog.type === "confirm") dialog.onConfirm();
                        closeDialog();
                    }}
                    onCancel={closeDialog}
                />
            )}
        </>
    );
};

export default TableModal;
