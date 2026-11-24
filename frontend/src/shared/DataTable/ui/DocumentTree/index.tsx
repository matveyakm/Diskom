import {useEffect, useMemo, useRef} from "react";
import {useEscapeKey} from "@/shared/hooks/useEscapeKey";
import type {MenuItem} from "@/shared/api/fetchMenuData/types";
import {formatDateForDisplay} from "@/shared/DataTable/dateUtils";
import {formatDocumentLabel} from "@/shared/DataTable/documentLabel";
import {StatusIcon} from "@/shared/DataTable/ui/StatusIcon";
import {useDocumentTree, type TreeNode, type TreeRoot} from "./useDocumentTree";
import styles from "./DocumentTree.module.scss";

type Props = {
    root: TreeRoot;
    menuData: MenuItem[] | undefined;
    onClose: () => void;
    onOpenDocument: (endpoint: string, id: number | string) => void;
};

const nodeTitle = (node: TreeNode): string =>
    node.meta?.item_title || node.meta?.name || node.endpoint;

const INDENT_PX = 20;

// Плоский список: глубина задаётся отступом, а не вложенными <ul>.
// Так на длинных цепочках не растёт DOM, а порядок обхода остаётся
// прежним (DFS, дети после родителя).
type FlatRow = {
    rowKey: string;
    node: TreeNode;
    depth: number;
    cycle: boolean;
};

const DocumentTreeModal = ({root, menuData, onClose, onOpenDocument}: Props) => {
    useEscapeKey(onClose);

    const {nodes, rootKey, currentKey, loading, error, reload} = useDocumentTree({
        open: true,
        root,
        menuData,
    });

    const rootMeta = menuData?.find(item => item.ref === root.endpoint);
    const rootLabel = formatDocumentLabel(rootMeta, root.row);

    const currentRef = useRef<HTMLDivElement | null>(null);
    useEffect(() => {
        if (loading || !currentKey) return;
        currentRef.current?.scrollIntoView({block: "center", behavior: "smooth"});
    }, [loading, currentKey]);

    const rows = useMemo(() => {
        const result: FlatRow[] = [];
        if (!rootKey) return result;

        const path = new Set<string>();
        let seq = 0;

        const walk = (key: string, depth: number) => {
            const node = nodes[key];
            if (!node) return;

            const rowKey = `${key}#${seq++}`;
            if (path.has(key)) {
                result.push({rowKey, node, depth, cycle: true});
                return;
            }

            result.push({rowKey, node, depth, cycle: false});
            path.add(key);
            for (const childKey of node.childKeys) {
                walk(childKey, depth + 1);
            }
            path.delete(key);
        };

        walk(rootKey, 0);
        return result;
    }, [nodes, rootKey]);

    return (
        <>
            <div className={styles.overlay} onClick={onClose}/>
            <div className={styles.window} role="dialog" aria-modal="true">
                <header className={styles.header}>
                    <div className={styles.titleInfo}>
                        <h3 className={styles.heading}>Связанные документы</h3>
                        <div className={styles.subtitle}>{rootLabel}</div>
                    </div>
                    <button type="button" className={styles.closeX} onClick={onClose} aria-label="Закрыть">
                        ✕
                    </button>
                </header>

                <div className={styles.body}>
                    {error && (
                        <div className={styles.error}>
                            <span>{error}</span>
                            <button type="button" className={styles.retry} onClick={reload}
                                    disabled={loading}>
                                {loading ? "Повторяем…" : "Повторить"}
                            </button>
                        </div>
                    )}
                    {loading && !error && !rootKey ? (
                        <div className={styles.state}>Загружаем связи…</div>
                    ) : rootKey ? (
                        <ul className={styles.tree}>
                            {rows.map(({rowKey, node, depth, cycle}) => {
                                if (cycle) {
                                    return (
                                        <li
                                            key={rowKey}
                                            className={styles.nodeItem}
                                            style={{paddingLeft: depth * INDENT_PX}}
                                        >
                                            <div className={styles.node}>
                                                <span className={styles.missing}>
                                                    цикл: {node.endpoint} #{node.id}
                                                </span>
                                            </div>
                                        </li>
                                    );
                                }

                                const isCurrent = node.key === currentKey;
                                const canOpen = !node.missing && !node.error;

                                return (
                                    <li
                                        key={rowKey}
                                        className={styles.nodeItem}
                                        style={{paddingLeft: depth * INDENT_PX}}
                                    >
                                        <div
                                            ref={isCurrent ? currentRef : undefined}
                                            className={`${styles.node} ${isCurrent ? styles.current : ""}`}
                                            onDoubleClick={() => {
                                                if (canOpen) onOpenDocument(node.endpoint, node.id);
                                            }}
                                        >
                                            <StatusIcon value={node.row?.status}/>

                                            <span className={styles.title}>{nodeTitle(node)}</span>

                                            {node.row?.dnumber ? (
                                                <span className={styles.number}>{String(node.row.dnumber)}</span>
                                            ) : null}

                                            {node.row?.ddate ? (
                                                <span className={styles.date}>{formatDateForDisplay(node.row.ddate)}</span>
                                            ) : null}

                                            {node.missing && <span className={styles.missing}>не найдено</span>}
                                            {node.error && <span className={styles.missing}>ошибка загрузки</span>}
                                            {node.cycle && <span className={styles.missing}>цикл</span>}

                                            {canOpen && !isCurrent && (
                                                <button
                                                    type="button"
                                                    className={styles.openBtn}
                                                    onClick={() => onOpenDocument(node.endpoint, node.id)}
                                                >
                                                    Открыть
                                                </button>
                                            )}
                                        </div>

                                        {node.missing && (
                                            <div className={styles.warning}>
                                                документ не найден: {node.endpoint} #{node.id}
                                            </div>
                                        )}

                                        {node.error && (
                                            <div className={styles.warning}>{node.error}</div>
                                        )}
                                    </li>
                                );
                            })}
                        </ul>
                    ) : !error ? (
                        <div className={styles.state}>Нет данных</div>
                    ) : null}
                </div>
            </div>
        </>
    );
};

export default DocumentTreeModal;
