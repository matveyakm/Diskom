import {useEscapeKey} from "@/shared/hooks/useEscapeKey";
import {MenuItem} from "@/shared/api/fetchMenuData/types";
import {TableRow} from "@/shared/DataTable/types";
import {formatDocumentLabel} from "@/shared/DataTable/documentLabel";
import styles from "./RelatedCreateModal.module.scss";

type Props = {
    sourceMeta?: MenuItem;
    sourceRow: TableRow;
    targets: MenuItem[];
    onSelect: (target: MenuItem) => void;
    onClose: () => void;
};

const RelatedCreateModal = ({sourceMeta, sourceRow, targets, onSelect, onClose}: Props) => {
    useEscapeKey(onClose);

    const sourceLabel = formatDocumentLabel(
        sourceMeta,
        sourceRow as unknown as Record<string, unknown>,
    );

    return (
        <>
            <div className={styles.overlay} onClick={onClose}/>
            <div className={styles.window} role="dialog" aria-modal="true">
                <header className={styles.header}>
                    <div className={styles.titleInfo}>
                        <h3 className={styles.title}>Ввести на основании</h3>
                        <div className={styles.subtitle}>{sourceLabel}</div>
                    </div>
                    <button type="button" className={styles.closeX} onClick={onClose} aria-label="Закрыть">
                        ✕
                    </button>
                </header>

                <div className={styles.body}>
                    {targets.length === 0 ? (
                        <div className={styles.empty}>Нет доступных видов документов</div>
                    ) : (
                        <ul className={styles.list}>
                            {targets.map(target => (
                                <li key={target.ref}>
                                    <button type="button" className={styles.item}
                                            onClick={() => onSelect(target)}>
                                        <span className={styles.itemTitle}>
                                            {target.item_title || target.name || target.ref}
                                        </span>
                                        {target.table_title && (
                                            <span className={styles.itemHint}>{target.table_title}</span>
                                        )}
                                    </button>
                                </li>
                            ))}
                        </ul>
                    )}
                </div>
            </div>
        </>
    );
};

export default RelatedCreateModal;
