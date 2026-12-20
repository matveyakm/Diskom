import {MenuItem} from "@/shared/api/fetchMenuData/types";
import {isDocumentEntity} from "@/shared/api/fetchMenuData/systemGroups";

// Цели: все документы группы «Документы» (кроме неактивных).
export const getRelatedTargets = (menuData: MenuItem[] | undefined): MenuItem[] =>
    (menuData ?? []).filter(item =>
        isDocumentEntity(item) &&
        item.status !== 0 &&
        !!item.ref &&
        item.ref !== "#"
    );
