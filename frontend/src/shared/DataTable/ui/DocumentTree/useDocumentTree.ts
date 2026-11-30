import {useCallback, useEffect, useRef, useState} from "react";
import {api} from "@/shared/api/AxiosClient";
import type {MenuItem} from "@/shared/api/fetchMenuData/types";

export type TreeRoot = {
    endpoint: string;
    id: number | string;
    row: Record<string, unknown>;
};

/** Паспорт дерева из link-сервиса: стабильный корень + пользовательское имя. */
export type TreeInfo = {
    id: number;
    root_endpoint: string;
    root_id: number;
    name: string;
};

export type TreeNode = {
    key: string;
    endpoint: string;
    id: number | string;
    row?: Record<string, unknown>;
    meta?: MenuItem;
    parentKey?: string;
    childKeys: string[];
    missing: boolean;
    cycle: boolean;
    error?: string;
};

type Args = {
    open: boolean;
    root: TreeRoot | null;
    menuData: MenuItem[] | undefined;
};

type Result = {
    nodes: Record<string, TreeNode>;
    rootKey: string | null;
    currentKey: string | null;
    loading: boolean;
    error: string | null;
    tree: TreeInfo | null;
    reload: () => void;
    renameTree: (name: string) => Promise<TreeInfo>;
};

type LinkEdge = {
    parent_endpoint: string;
    parent_id: number;
    child_endpoint: string;
    child_id: number;
};

type ComponentResponse = {
    root?: {endpoint: string; id: number};
    edges?: LinkEdge[] | null;
    tree?: TreeInfo | null;
};

const keyOf = (endpoint: string, id: number | string): string => `${endpoint}:${id}`;

const num = (value: unknown): number => {
    const n = Number(value ?? 0);
    return Number.isFinite(n) ? n : 0;
};

const sortChildKeys = (nodes: Record<string, TreeNode>, keys: string[]): string[] =>
    [...new Set(keys)].sort((a, b) => {
        const ra = nodes[a]?.row;
        const rb = nodes[b]?.row;
        const da = String(ra?.ddate ?? "");
        const db = String(rb?.ddate ?? "");
        if (da !== db) return da < db ? -1 : 1;
        const ea = nodes[a]?.endpoint ?? "";
        const eb = nodes[b]?.endpoint ?? "";
        if (ea !== eb) return ea < eb ? -1 : 1;
        return num(ra?.id) - num(rb?.id);
    });

export const useDocumentTree = ({open, root, menuData}: Args): Result => {
    const [nodes, setNodes] = useState<Record<string, TreeNode>>({});
    const [rootKey, setRootKey] = useState<string | null>(null);
    const [currentKey, setCurrentKey] = useState<string | null>(null);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [reloadToken, setReloadToken] = useState(0);
    const [tree, setTree] = useState<TreeInfo | null>(null);
    const [renameRoot, setRenameRoot] = useState<{endpoint: string; id: number | string} | null>(null);
    const lastRootKey = useRef<string | null>(null);

    useEffect(() => {
        if (!open || !root) return;

        let cancelled = false;

        const currentKeyValue = keyOf(root.endpoint, root.id);
        const isNewRoot = lastRootKey.current !== currentKeyValue;
        lastRootKey.current = currentKeyValue;

        if (isNewRoot) {
            setError(null);
            setNodes({});
            setRootKey(null);
            setTree(null);
            setRenameRoot(null);
        }

        (async () => {
            setLoading(true);
            setCurrentKey(currentKeyValue);

            let component: ComponentResponse;
            try {
                component = await api.get<ComponentResponse>("/api/document_link/component", {
                    params: {
                        endpoint: root.endpoint,
                        id: String(root.id),
                    },
                    timeout: 10000,
                });
            } catch (err) {
                if (cancelled) return;
                console.error("[tree] не удалось получить связи", err);
                setError("Не удалось получить связи: link-сервис недоступен");
                setLoading(false);
                return;
            }
            if (cancelled) return;

            if (!component || typeof component !== "object" || !component.root
                || typeof component.root.endpoint !== "string" || !component.root.id) {
                console.error("[tree] некорректный ответ link-сервиса", component);
                setError("Не удалось получить связи: link-сервис недоступен");
                setLoading(false);
                return;
            }

            const edges = Array.isArray(component.edges) ? component.edges : [];
            const componentRoot = {endpoint: component.root.endpoint, id: component.root.id};
            setTree(component.tree ?? null);
            setRenameRoot(componentRoot);

            const specs = new Map<string, {endpoint: string; id: number | string}>();
            const addSpec = (endpoint: string, id: number | string) => {
                const key = keyOf(endpoint, id);
                if (!specs.has(key)) specs.set(key, {endpoint, id});
            };
            addSpec(componentRoot.endpoint, componentRoot.id);
            addSpec(root.endpoint, root.id);
            for (const edge of edges) {
                addSpec(edge.parent_endpoint, edge.parent_id);
                addSpec(edge.child_endpoint, edge.child_id);
            }

            const groups = new Map<string, number[]>();
            for (const spec of specs.values()) {
                const id = Number(spec.id);
                if (!Number.isFinite(id) || id <= 0) continue;
                const list = groups.get(spec.endpoint) ?? [];
                list.push(id);
                groups.set(spec.endpoint, list);
            }

            const details = new Map<string, Record<string, unknown>>();
            const failedEndpoints = new Set<string>();
            const failedKeys = new Set<string>();
            await Promise.all([...groups.entries()].map(async ([endpoint, ids]) => {
                for (let i = 0; i < ids.length; i += 100) {
                    const chunk = ids.slice(i, i + 100);
                    try {
                        const response = await api.get<{data?: Record<string, unknown>[]} | Record<string, unknown>[]>(
                            `/api/${endpoint}`,
                            {params: {ids: chunk.join(","), limit: "100"}, timeout: 10000},
                        );
                        if (!response || typeof response !== "object") {
                            throw new Error("Invalid details response");
                        }
                        const rows = Array.isArray(response)
                            ? response
                            : (Array.isArray(response.data) ? response.data : []);
                        for (const row of rows) {
                            const id = num(row.id);
                            if (id > 0) details.set(keyOf(endpoint, id), row);
                        }
                    } catch (err) {
                        if (!cancelled) {
                            console.error(`[tree] не удалось загрузить ${endpoint}`, err);
                            failedEndpoints.add(endpoint);
                            for (const id of chunk) failedKeys.add(keyOf(endpoint, id));
                        }
                    }
                }
            }));
            if (cancelled) return;

            const nextNodes: Record<string, TreeNode> = {};
            const upsert = (endpoint: string, id: string | number): TreeNode => {
                const key = keyOf(endpoint, id);
                const existing = nextNodes[key];
                if (existing) return existing;

                const baseRow = key === currentKeyValue
                    ? root.row
                    : undefined;
                const row = details.get(key) ?? baseRow;
                const loadFailed = !row && failedKeys.has(key);
                const node: TreeNode = {
                    key,
                    endpoint,
                    id,
                    row,
                    meta: menuData?.find(item => item.ref === endpoint),
                    childKeys: [],
                    missing: !row && !loadFailed,
                    cycle: false,
                    error: loadFailed ? `не удалось загрузить: ${endpoint} #${id}` : undefined,
                };
                nextNodes[key] = node;
                return node;
            };

            const componentRootKey = keyOf(componentRoot.endpoint, componentRoot.id);
            upsert(root.endpoint, root.id);
            upsert(componentRoot.endpoint, componentRoot.id);

            for (const edge of edges) {
                if (!edge.parent_endpoint || !edge.child_endpoint) continue;
                const parentKey = keyOf(edge.parent_endpoint, num(edge.parent_id));
                const childKey = keyOf(edge.child_endpoint, num(edge.child_id));
                if (parentKey === childKey) {
                    const node = upsert(edge.child_endpoint, num(edge.child_id));
                    node.cycle = true;
                    continue;
                }
                const parent = upsert(edge.parent_endpoint, num(edge.parent_id));
                const child = upsert(edge.child_endpoint, num(edge.child_id));
                if (!parent.childKeys.includes(childKey)) parent.childKeys.push(childKey);
                if (!child.parentKey) child.parentKey = parentKey;
            }

            for (const node of Object.values(nextNodes)) {
                node.childKeys = sortChildKeys(nextNodes, node.childKeys);
            }

            setError(failedEndpoints.size > 0
                ? `Не удалось загрузить реквизиты: ${[...failedEndpoints].join(", ")}. Часть дерева может быть неполной.`
                : null);

            setNodes(nextNodes);
            setRootKey(componentRootKey);
            setCurrentKey(currentKeyValue);
            setLoading(false);
        })().catch(err => {
            if (cancelled) return;
            console.error("[tree] не удалось построить дерево", err);
            setError("Не удалось построить дерево");
            setLoading(false);
        });

        return () => {
            cancelled = true;
        };
    }, [open, root, menuData, reloadToken]);

    // Имя ставится с любого узла: link-сервис сам поднимается до корня
    // тем же CTE, поэтому фронту достаточно знать корень компоненты.
    const renameTree = useCallback(async (name: string): Promise<TreeInfo> => {
        if (!renameRoot) throw new Error("tree root is unknown");
        const saved = await api.put<TreeInfo>("/api/document_link/tree", {
            endpoint: renameRoot.endpoint,
            id: Number(renameRoot.id),
            name,
        }, {timeout: 10000});
        setTree(saved);
        return saved;
    }, [renameRoot]);

    return {
        nodes,
        rootKey,
        currentKey,
        loading,
        error,
        tree,
        reload: () => setReloadToken(value => value + 1),
        renameTree,
    };
};
