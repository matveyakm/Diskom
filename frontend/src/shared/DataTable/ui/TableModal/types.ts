import {FormBlock, FormField} from "@/entities/document/types";
import {BasisLink, TableRow} from "@/shared/DataTable/types";
import {MenuItem} from "@/shared/api/fetchMenuData/types";

export type TableModalProps<T extends TableRow = TableRow> = {
    selectedRow: T | null;
    onClose: () => void;
    docName: string;
    fields: FormField[];
    blocks?: FormBlock[];
    mode: "edit" | "create";
    tableMeta?: MenuItem;
    /** Куда показать сохранённую/проведённую запись (вместо закрытия).
     * Родитель обычно переключает модалку в просмотр этой строки. */
    onSavedRow?: (row: T) => void;
    /** Основание для создаваемого документа (только режим create). */
    basis?: BasisLink;
    /** Открыть карточку другого документа (клик по строке основания). */
    onOpenDocument?: (endpoint: string, id: number | string) => void;
    /** Открыть дерево связанных документов. */
    onOpenTree?: () => void;
    canOpenTree?: boolean;
    /** Создан корневой документ (без основания) — можно предложить имя дерева. */
    onRootCreated?: (row: T) => void;
};

export type FieldRowProps = {
    field: FormField;
    value: unknown;
    isEditing: boolean;
    error?: boolean;
    bare?: boolean;
    /** ref текущей сущности (docName === ref) для файловых URL /api/<ref>/files */
    serviceRef?: string;
    /** id просматриваемой/редактируемой строки — для списка файлов документа */
    docId?: number | string;
};
