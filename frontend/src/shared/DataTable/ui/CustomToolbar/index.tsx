import styles from "./CustomToolbar.module.scss";
import Edit from "@/assets/icons/edit.svg?react";
import Tree from "@/assets/icons/account_tree.svg?react";
import Print from "@/assets/icons/printer.svg?react";
import Next from "@/assets/icons/double_arrow_right.svg?react";
import Add from "@/assets/icons/add.svg?react";
import Filter from "@/assets/icons/filter.svg?react";
import {useEffect, useState} from "react";
import type {TableRow} from "@/shared/DataTable/types";

type Props = {
    onAdd: () => void;
    onEdit: () => void;
    onCreateRelated?: () => void;
    canCreateRelated?: boolean;
    onOpenTree?: () => void;
    canOpenTree?: boolean;
    onPrint?: () => void;
    canPrint?: boolean;
    selectedRow: TableRow | null;
    tableName?: string;
    totalCount?: number;
    activeFilterCount?: number;
    onOpenFilters?: () => void;
};

const CustomToolbar = ({onAdd, onEdit, onCreateRelated, canCreateRelated, onOpenTree, canOpenTree, onPrint, canPrint, selectedRow, tableName, totalCount, activeFilterCount, onOpenFilters}: Props) => {
    // Держим последнюю выделенную строку, чтобы при снятии выделения
    // иконки успели плавно уйти вместе с группой, а не пропали раньше неё.
    const [displayRow, setDisplayRow] = useState<TableRow | null>(selectedRow);
    useEffect(() => {
        if (selectedRow) setDisplayRow(selectedRow);
    }, [selectedRow]);

    const row = selectedRow ?? displayRow;
    const selectedStatus = row ? Number((row as unknown as Record<string, unknown>).status) : null;
    return (
        <div className={styles.toolbar}>
            <span className={styles.tableName}>
                {tableName}
                {totalCount != null && (
                    <span className={styles.count}>Найдено: {totalCount}</span>
                )}
            </span>

            <div className={styles.actionsWrapper}>
                {onOpenFilters && (
                    <button type="button" className={styles.filterButton} onClick={onOpenFilters}>
                        <Filter/>
                        Фильтры
                        {(activeFilterCount ?? 0) > 0 && (
                            <span className={styles.filterBadge}>{activeFilterCount}</span>
                        )}
                    </button>
                )}
                <div className={`${styles.editNav} ${selectedRow ? styles.visible : ""}`}>
                    <div className={styles.modalBtn} title="Редактировать"
                         onClick={(e) => {
                             e.stopPropagation();
                             onEdit();
                             window.getSelection()?.removeAllRanges();
                         }}>
                        <Edit/>
                    </div>
                    {canOpenTree && row && selectedStatus !== 0 && (
                        <div className={styles.modalBtn} title="Связанные документы"
                             onClick={(e) => {
                                 e.stopPropagation();
                                 onOpenTree?.();
                             }}>
                            <Tree/>
                        </div>
                    )}
                    {canPrint && row && (
                        <div className={styles.modalBtn} title="Печать"
                             onClick={(e) => {
                                 e.stopPropagation();
                                 onPrint?.();
                             }}>
                            <Print/>
                        </div>
                    )}
                    {canCreateRelated && row && selectedStatus !== 0 && (
                        <div className={styles.modalBtn} title="Ввести на основании"
                             onClick={(e) => {
                                 e.stopPropagation();
                                 onCreateRelated?.();
                             }}>
                            <Next/>
                        </div>
                    )}
                </div>

                {onOpenFilters && (
                    <button type="button" className={styles.filterButton} onClick={onOpenFilters}>
                        <Filter/>
                        Фильтры
                        {(activeFilterCount ?? 0) > 0 && (
                            <span className={styles.filterBadge}>{activeFilterCount}</span>
                        )}
                    </button>
                )}

                <button type="button" className={styles.addButton} onClick={onAdd}>
                    <Add />
                    Добавить
                </button>
            </div>
        </div>
    );
};

export default CustomToolbar;
