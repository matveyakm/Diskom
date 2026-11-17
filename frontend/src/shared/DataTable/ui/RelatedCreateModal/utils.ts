import {MenuItem} from "@/shared/api/fetchMenuData/types";
import {parseActionConfig} from "@/shared/api/actionPipeline";

// Шаг пайплайна с явным map отправляет только перечисленные поля.
// Системная пара основания в такой map не попадает, поэтому такие виды
// нельзя безопасно создавать «на основании» без правки их конфига.
export const hasExplicitMap = (raw: string | undefined): boolean => {
    const steps = parseActionConfig(raw);
    if (!steps?.length) return false;
    return steps.some(step => {
        const map = step.map;
        if (!map) return false;
        return Array.isArray(map) ? map.length > 0 : Object.keys(map).length > 0;
    });
};

// Цели: документы группы 2, чей on_save_new не теряет пару основания.
export const getRelatedTargets = (menuData: MenuItem[] | undefined): MenuItem[] =>
    (menuData ?? []).filter(item =>
        !item.is_group &&
        item.id_group === 2 &&
        item.status !== 0 &&
        !!item.ref &&
        item.ref !== "#" &&
        !hasExplicitMap(item.on_save_new)
    );

