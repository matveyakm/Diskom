import {FieldRow} from "@/shared/DataTable/ui/TableModal/FieldRow";
import styles from "@/shared/DataTable/ui/TableModal/TableModal.module.scss";
import {BlockRenderProps} from "./blockRegistry";

// Табличка "падеж × ФИО": строки и колонки задаются в конфиге блока
// (rows: [{label, fields}], columns: ["Ф", "И", "О"]).
// Поля вне строк рисуются обычным списком под таблицей.
export const DeclensionTable = ({block, fields, getValue, isEditing, errors, serviceRef, docId}: BlockRenderProps) => {
    const byName = new Map(fields.map(f => [f.field, f]));
    const covered = new Set((block.rows ?? []).flatMap(r => r.fields));
    const rest = fields.filter(f => !covered.has(f.field));

    // В конфиге колонки могут быть заданы короткими кодами ("Ф", "И", "О").
    // Для заголовков берём полные названия из label полей первой строки
    // ("Фамилия", "Имя", "Отчество"), убирая суффикс падежа.
    const firstRowFields = block.rows?.[0]?.fields ?? [];
    const columnLabels = (block.columns ?? []).map((column, idx) => {
        if (column.trim().length > 2) return column;
        const fieldName = firstRowFields[idx];
        const label = fieldName ? byName.get(fieldName)?.label : undefined;
        if (!label) return column;
        const base = label.replace(/\s*\([^)]*\)\s*$/, "").trim();
        return base || column;
    });

    return (
        <>
            <table className={styles.blockTable}>
                <colgroup>
                    <col className={styles.blockTableLabelCol}/>
                    {(block.columns ?? []).map((_, idx) => <col key={`col-${idx}`}/>)}
                </colgroup>
                {block.columns && (
                    <thead>
                        <tr>
                            <th/>
                            {columnLabels.map((c, idx) => <th key={`${c}-${idx}`} scope="col">{c}</th>)}
                        </tr>
                    </thead>
                )}
                <tbody>
                    {(block.rows ?? []).map(row => (
                        <tr key={row.label}>
                            <th scope="row">{row.label}</th>
                            {row.fields.map(name => {
                                const field = byName.get(name);
                                if (!field) return null;
                                return (
                                    <td key={name} className={errors[name] ? styles.fieldError : ""}>
                                        <FieldRow field={field} value={getValue(name)} isEditing={isEditing} error={errors[name]} bare serviceRef={serviceRef} docId={docId}/>
                                    </td>
                                );
                            })}
                        </tr>
                    ))}
                </tbody>
            </table>
            {rest.map(field => (
                <FieldRow
                    key={field.field}
                    field={field}
                    value={getValue(field.field)}
                    isEditing={isEditing}
                    error={errors[field.field]}
                    bare
                    serviceRef={serviceRef}
                    docId={docId}
                />
            ))}
        </>
    );
};
