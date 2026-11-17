import {useEffect, useRef, type ReactNode} from "react";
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

const DocumentTreeModal = ({root, menuData, onClose, onOpenDocument}: Props) => {
    useEscapeKey(onClose);

    const {nodes, rootKey, currentKey, loading, error} = useDocumentTree({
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

    const renderNode = (key: string, path: Set<string>): ReactNode => {
        const node = nodes[key];
        if (!node) return null;

        if (path.has(key)) {
            return (
                <li key={`cycle-${key}`} className={styles.nodeItem}>
                    <div className={styles.node}>
                        <span className={styles.missing}>цикл: {node.endpoint} #{node.id}</span>
                    </div>
                </li>
            );
        }

        const nextPath = new Set(path);
        nextPath.add(key);

        const isCurrent = key === currentKey;
        const hasChildren = node.childKeys.length > 0;
        const canOpen = !node.missing;

        return (
            <li key={key} className={styles.nodeItem}>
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

                {hasChildren && (
                    <ul className={styles.children}>
                        {node.childKeys.map(childKey => renderNode(childKey, nextPath))}
                    </ul>
                )}
            </li>
        );
    };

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
                    {error && <div className={styles.error}>{error}</div>}
                    {loading ? (
                        <div className={styles.state}>Строим дерево…</div>
                    ) : rootKey ? (
                        <ul className={styles.tree}>
                            {renderNode(rootKey, new Set())}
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
