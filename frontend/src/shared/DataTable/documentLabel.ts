import type {MenuItem} from "@/shared/api/fetchMenuData/types";
import {formatDateForDisplay} from "@/shared/DataTable/dateUtils";

/** Человекочитаемая подпись документа: вид, номер, дата. */
export const formatDocumentLabel = (
    meta: Pick<MenuItem, "item_title" | "name" | "ref"> | undefined,
    row: Record<string, unknown> | null | undefined,
): string => {
    const title = meta?.item_title || meta?.name || meta?.ref || "Документ";
    const number = row?.dnumber ? String(row.dnumber) : "";
    const rawDate = row?.ddate ? formatDateForDisplay(row.ddate) : "";
    const date = rawDate && rawDate !== "—" ? rawDate : "";
    return [title, number, date ? `от ${date}` : ""].filter(Boolean).join(" ");
};
