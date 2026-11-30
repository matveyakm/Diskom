import {flexRender} from "@tanstack/react-table";
import styles from "./DataTable.module.scss";
import {useTable} from "@/shared/DataTable/hooks/useTable";
import CustomToolbar from "@/shared/DataTable/ui/CustomToolbar";
import {useModal} from "@/shared/DataTable/hooks/useModal";
import {useContextMenu} from "@/shared/DataTable/hooks/useContextMenu";
import {useRowSelection} from "@/shared/DataTable/hooks/useRowSelection";
import React, {useMemo, useRef, useState} from "react";
import {useOnClickOutside} from "usehooks-ts";
import TableModal from "@/shared/DataTable/ui/TableModal";
import ContextMenu from "@/shared/DataTable/ui/ContextMenu";
import Pagination from "./ui/Pagination";
import { asElementRef } from "@/shared/utils/refUtils";
import {BasisLink, DocumentsTableProps, TableRow} from "@/shared/DataTable/types";
import {FiltersModal} from "@/shared/DataTable/ui/FiltersModal";
import RelatedCreateModal from "@/shared/DataTable/ui/RelatedCreateModal";
import {getRelatedTargets} from "@/shared/DataTable/ui/RelatedCreateModal/utils";
import {formatDocumentLabel} from "@/shared/DataTable/documentLabel";
import DocumentTreeModal from "@/shared/DataTable/ui/DocumentTree";
import type {TreeRoot} from "@/shared/DataTable/ui/DocumentTree/useDocumentTree";
import TreeNameModal from "@/shared/DataTable/ui/TreeNameModal";
import {PrintModal} from "@/shared/DataTable/ui/PrintModal";
import {parseActionConfig} from "@/shared/api/actionPipeline";
import type {FormBlock, FormField} from "@/entities/document/types";
import type {MenuItem} from "@/shared/api/fetchMenuData/types";
import {parseFormBlocks, parseFormFields} from "@/shared/api/fetchMenuData/utils";
import {isDocumentEntity, isTreeEntity} from "@/shared/api/fetchMenuData/systemGroups";
import {api} from "@/shared/api/AxiosClient";

type ForeignModal = {
    tableMeta: MenuItem;
    fields: FormField[];
    blocks: FormBlock[];
    row: TableRow | null;
    mode: "create" | "edit";
    basis?: BasisLink;
};

const rowAllowsTree = (row: TableRow | null | undefined): boolean =>
    Number((row as unknown as Record<string, unknown> | null)?.status) !== 0;

// Печать — там же, где проведение (та же capability, что в карточке).
const canPrintMeta = (meta?: MenuItem): boolean =>
    (parseActionConfig(meta?.on_acceptance)?.length ?? 0) > 0;

const DataTable = <T extends TableRow = TableRow>({
                        columns,
                        rows,
                        docName,
                        fields,
                        blocks,
                        pageIndex,
                        pageCount,
                        onPageChange,
                        tableMeta,
                        menuData,
                        sort,
                        columnFilters,
                        totalCount,
                        hasActiveFilters,
                        onApplyFilters,
                        onClearFilters,
                    }: DocumentsTableProps<T>) => {
    const [filtersOpen, setFiltersOpen] = useState(false);

    const activeFilterCount = useMemo(
        () => Object.values(columnFilters ?? {}).filter(
            s => s && (s.cond != null || s.checked != null),
        ).length,
        [columnFilters]
    );

    const {table} = useTable<T>({columns, rows, fields, serviceRef: docName});
    const {isOpen, data: selectedRow, mode, openForEdit, openForCreate, close} = useModal<T>();
    const {menu, openMenu, closeMenu} = useContextMenu<T>();
    const {activeRow, selectRow, clearSelection} = useRowSelection<T>();
    const tableName = tableMeta?.table_title;

    const [relatedOpen, setRelatedOpen] = useState(false);
    const [relatedSource, setRelatedSource] = useState<T | null>(null);
    const [foreignModal, setForeignModal] = useState<ForeignModal | null>(null);
    const [treeRoot, setTreeRoot] = useState<TreeRoot | null>(null);
    const [treeNamePrompt, setTreeNamePrompt] = useState<{
        endpoint: string;
        id: number | string;
        defaultName: string;
    } | null>(null);
    const [printTarget, setPrintTarget] = useState<{row: TableRow; meta: MenuItem} | null>(null);

    const relatedTargets = useMemo(() => getRelatedTargets(menuData), [menuData]);
    const canTreeType = isTreeEntity(tableMeta);
    const canCreateRelated =
        isDocumentEntity(tableMeta) &&
        relatedTargets.length > 0;

    const wrapperRef = useRef<HTMLDivElement>(null);

    useOnClickOutside(asElementRef(wrapperRef), () => {
        clearSelection();
        closeMenu();
    });

    const onEdit = () => {
        if (activeRow) {
            openForEdit(activeRow);
            window.getSelection()?.removeAllRanges();
        }
    };

    const openRelatedCreate = (row: T | null) => {
        if (!row || !tableMeta || !canCreateRelated) return;
        if (Number((row as unknown as Record<string, unknown>).status) === 0) return;
        setRelatedSource(row);
        setRelatedOpen(true);
    };

    const openTree = (row: TableRow | null, meta?: MenuItem) => {
        if (!row || !meta || !isTreeEntity(meta) || !rowAllowsTree(row)) return;
        setTreeRoot({
            endpoint: meta.ref,
            id: row.id,
            row: row as unknown as Record<string, unknown>,
        });
    };

    // Корневой документ создан — предлагаем имя дерева. Имя необязательно:
    // при недоступном link-сервисе его можно поставить позже карандашиком.
    const handleRootCreated = (row: T) => {
        if (!tableMeta || row?.id == null) return;
        setTreeNamePrompt({
            endpoint: tableMeta.ref,
            id: row.id,
            defaultName: formatDocumentLabel(tableMeta, row as unknown as Record<string, unknown>),
        });
    };

    const openPrint = (row: TableRow | null, meta?: MenuItem) => {
        if (!row || !meta || !canPrintMeta(meta)) return;
        setPrintTarget({row, meta});
    };

    const handleSelectRelatedTarget = (target: MenuItem) => {
        const source = relatedSource;
        setRelatedOpen(false);
        setRelatedSource(null);
        if (!source || !tableMeta) return;

        setForeignModal({
            tableMeta: target,
            fields: parseFormFields(target.item_fields),
            blocks: parseFormBlocks(target.item_fields),
            row: null,
            mode: "create",
            basis: {
                id: source.id,
                endpoint: tableMeta.ref,
                label: formatDocumentLabel(tableMeta, source as unknown as Record<string, unknown>),
            },
        });
    };

    const openForeignDocument = async (endpoint: string, id: number | string) => {
        const meta = menuData?.find(item => item.ref === endpoint);
        if (!meta) {
            console.error(`[related] вид "${endpoint}" не найден в system_object`);
            return;
        }
        try {
            const row = await api.get<Record<string, unknown>>(`/api/${endpoint}`, {
                params: {id: String(id)},
            });
            setForeignModal({
                tableMeta: meta,
                fields: parseFormFields(meta.item_fields),
                blocks: parseFormBlocks(meta.item_fields),
                row: row as unknown as TableRow,
                mode: "edit",
            });
        } catch (err) {
            console.error(`[related] не удалось открыть ${endpoint} #${id}`, err);
        }
    };

    return (
        <div className={styles.wrapper} ref={wrapperRef}>
            <div className={styles.tableContainer}>
                <CustomToolbar
                    selectedRow={activeRow}
                    onAdd={openForCreate}
                    onEdit={onEdit}
                    onCreateRelated={() => openRelatedCreate(activeRow)}
                    canCreateRelated={canCreateRelated}
                    onOpenTree={() => openTree(activeRow, tableMeta)}
                    canOpenTree={canTreeType}
                    onPrint={() => openPrint(activeRow, tableMeta)}
                    canPrint={canPrintMeta(tableMeta)}
                    tableName={tableName}
                    totalCount={totalCount}
                    activeFilterCount={activeFilterCount}
                    onOpenFilters={onApplyFilters ? () => setFiltersOpen(true) : undefined}
                />
                <div className={styles.tableScroll}>
                    <table className={styles.table}>
                        <thead>
                        {table.getHeaderGroups().map(headerGroup => (
                            <tr key={headerGroup.id}>
                                {headerGroup.headers.map(header => (
                                    <th key={header.id} style={{width: header.getSize(), position: 'relative'}}>
                                        <div className={styles.headerContent}>
                                            {flexRender(
                                                header.column.columnDef.header,
                                                header.getContext()
                                            )}
                                        </div>
                                        <div
                                            onMouseDown={header.getResizeHandler()}
                                            onTouchStart={header.getResizeHandler()}
                                            className={styles.resizer}
                                        />
                                    </th>
                                ))}
                            </tr>
                        ))}
                        </thead>

                        <tbody>
                        {table.getRowModel().rows.length === 0 ? (
                            <tr>
                                <td colSpan={columns.length} className={styles.emptyCell}>
                                    {hasActiveFilters ? (
                                        <>
                                            <div>Ничего не найдено</div>
                                            <button type="button" className={styles.resetFiltersBtn}
                                                    onClick={onClearFilters}>
                                                Сбросить фильтры
                                            </button>
                                        </>
                                    ) : (
                                        "Нет данных для отображения"
                                    )}
                                </td>
                            </tr>
                        ) : (
                            table.getRowModel().rows.map(row => (
                                <tr
                                    key={row.id}
                                    className={`${styles.row} ${activeRow?.id === row.original.id ? styles.rowActive : ""}`}
                                    onClick={(e) => {
                                        e.stopPropagation();
                                        selectRow(row.original as T);
                                    }}
                                    onDoubleClick={() => {
                                        openForEdit(row.original as T);
                                        window.getSelection()?.removeAllRanges();
                                    }}
                                    onContextMenu={(e) => {
                                        selectRow(row.original as T);
                                        openMenu(e, row.original as T);
                                    }}
                                >
                                    {row.getVisibleCells().map(cell => (
                                        <td key={cell.id} style={{width: cell.column.getSize()}}>
                                            <div className={styles.cellEllipsis}>
                                                {flexRender(
                                                    cell.column.columnDef.cell,
                                                    cell.getContext()
                                                )}
                                            </div>
                                        </td>
                                    ))}
                                </tr>
                            ))
                        )}
                        </tbody>
                    </table>
                </div>
            </div>

            <div className={styles.footer}>
                <Pagination
                    pageIndex={pageIndex}
                    pageCount={pageCount}
                    onPageChange={onPageChange}
                />
            </div>

            {isOpen && selectedRow && (
                <TableModal
                    selectedRow={selectedRow}
                    onClose={close}
                    // После сохранения/проведения — просмотр записанной строки
                    // (openForEdit без флага правок открывается просмотром).
                    onSavedRow={(row) => openForEdit(row)}
                    docName={docName ?? "Документ"}
                    fields={fields ?? []}
                    blocks={blocks}
                    mode={mode}
                    tableMeta={tableMeta}
                    onOpenDocument={openForeignDocument}
                    onOpenTree={() => openTree(selectedRow, tableMeta)}
                    canOpenTree={canTreeType && rowAllowsTree(selectedRow)}
                    onRootCreated={canTreeType ? handleRootCreated : undefined}
                />
            )}

            {relatedOpen && relatedSource && (
                <RelatedCreateModal
                    sourceMeta={tableMeta}
                    sourceRow={relatedSource}
                    targets={relatedTargets}
                    onSelect={handleSelectRelatedTarget}
                    onClose={() => {
                        setRelatedOpen(false);
                        setRelatedSource(null);
                    }}
                />
            )}

            {foreignModal && (
                <TableModal
                    selectedRow={foreignModal.row}
                    onClose={() => setForeignModal(null)}
                    onSavedRow={(row) => setForeignModal(prev => prev
                        ? {...prev, row, mode: "edit", basis: undefined}
                        : prev)}
                    docName={foreignModal.tableMeta.ref}
                    fields={foreignModal.fields}
                    blocks={foreignModal.blocks}
                    mode={foreignModal.mode}
                    tableMeta={foreignModal.tableMeta}
                    basis={foreignModal.basis}
                    onOpenDocument={openForeignDocument}
                    onOpenTree={() => openTree(foreignModal.row, foreignModal.tableMeta)}
                    canOpenTree={isTreeEntity(foreignModal.tableMeta) && rowAllowsTree(foreignModal.row)}
                />
            )}

            {treeRoot && (
                <DocumentTreeModal
                    root={treeRoot}
                    menuData={menuData}
                    onClose={() => setTreeRoot(null)}
                    onOpenDocument={(endpoint, id) => {
                        setTreeRoot(null);
                        void openForeignDocument(endpoint, id);
                    }}
                />
            )}

            {treeNamePrompt && (
                <TreeNameModal
                    defaultName={treeNamePrompt.defaultName}
                    onClose={() => setTreeNamePrompt(null)}
                    onSave={async (name) => {
                        await api.put("/api/document_link/tree", {
                            endpoint: treeNamePrompt.endpoint,
                            id: Number(treeNamePrompt.id),
                            name,
                        }, {timeout: 10000});
                    }}
                />
            )}

            {printTarget && (
                <PrintModal
                    docName={printTarget.meta.ref}
                    rowId={printTarget.row.id}
                    docTitle={`${printTarget.meta.item_title || printTarget.meta.name || printTarget.meta.ref} ${
                        String((printTarget.row as unknown as Record<string, unknown>).dnumber ?? "")
                    }`.trim()}
                    onClose={() => setPrintTarget(null)}
                />
            )}

            {filtersOpen && onApplyFilters && (
                <FiltersModal
                    docName={docName}
                    columns={columns}
                    formFields={fields ?? []}
                    sort={sort ?? null}
                    filters={columnFilters ?? {}}
                    onApply={onApplyFilters}
                    onClose={() => setFiltersOpen(false)}
                />
            )}

            {menu.visible && (
                <ContextMenu
                    menu={menu}
                    onClose={closeMenu}
                    onEdit={onEdit}
                    onCreateRelated={row => openRelatedCreate(row as T)}
                    canCreateRelated={canCreateRelated}
                    onOpenTree={row => openTree(row, tableMeta)}
                    canOpenTree={canTreeType}
                    onPrint={row => openPrint(row, tableMeta)}
                    canPrint={canPrintMeta(tableMeta)}
                />
            )}

        </div>
    );
};

export default DataTable;