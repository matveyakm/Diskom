import styles from "@/shared/DataTable/ui/ContextMenu/ContextMenu.module.scss";
import Tree from "@/assets/icons/account_tree.svg?react";
import Edit from "@/assets/icons/edit.svg?react";
import Print from "@/assets/icons/printer.svg?react";
import Next from "@/assets/icons/double_arrow_right.svg?react";
import type {ContextMenuState} from "@/shared/DataTable/hooks/useContextMenu";
import type {TableRow} from "@/shared/DataTable/types";
import {useOnClickOutside} from "usehooks-ts";
import React, {useRef} from "react";
import { asElementRef } from "@/shared/utils/refUtils";

type Props = {
    menu: ContextMenuState;
    onClose: () => void;
    onEdit: () => void;
    onCreateRelated?: (row: TableRow) => void;
    canCreateRelated?: boolean;
    onOpenTree?: (row: TableRow) => void;
    canOpenTree?: boolean;
    onPrint?: (row: TableRow) => void;
    canPrint?: boolean;
}

const ContextMenu = ({menu, onClose, onEdit, onCreateRelated, canCreateRelated, onOpenTree, canOpenTree, onPrint, canPrint}: Props) => {
    const menuRef = useRef<HTMLDivElement>(null);

    useOnClickOutside(
        asElementRef(menuRef),
        () => {
            if (menu.visible) onClose();
        }
    );

    if (!menu.visible) return null;

    return (
        <div
            ref={menuRef}
            className={styles.contextMenu}
            style={{top: menu.y, left: menu.x}}
        >
            <div className={styles.contextBtn}
                 onClick={(e) => {
                     e.stopPropagation();
                     onEdit();
                     onClose();
                     window.getSelection()?.removeAllRanges();
                 }}>
                <Edit/>
            </div>
            {canOpenTree && menu.row
                && Number((menu.row as unknown as Record<string, unknown>).status) !== 0 && (
                <div className={styles.contextBtn}
                     title="Связанные документы"
                     onClick={(e) => {
                         e.stopPropagation();
                         onClose();
                         onOpenTree?.(menu.row as TableRow);
                     }}>
                    <Tree/>
                </div>
            )}
            {canPrint && menu.row && (
                <div className={styles.contextBtn}
                     title="Печать"
                     onClick={(e) => {
                         e.stopPropagation();
                         onClose();
                         onPrint?.(menu.row as TableRow);
                     }}>
                    <Print/>
                </div>
            )}
            {canCreateRelated && menu.row
                && Number((menu.row as unknown as Record<string, unknown>).status) !== 0 && (
                <div className={styles.contextBtn}
                     title="Ввести на основании"
                     onClick={(e) => {
                         e.stopPropagation();
                         onClose();
                         onCreateRelated?.(menu.row as TableRow);
                     }}>
                    <Next/>
                </div>
            )}
        </div>
    );
};

export default ContextMenu;