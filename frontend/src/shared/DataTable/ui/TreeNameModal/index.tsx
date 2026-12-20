import {useState} from "react";
import {useEscapeKey} from "@/shared/hooks/useEscapeKey";
import styles from "./TreeNameModal.module.scss";

type Props = {
    /** Подпись корневого документа — предлагаем как имя по умолчанию. */
    defaultName: string;
    onSave: (name: string) => Promise<void>;
    onClose: () => void;
};

const TreeNameModal = ({defaultName, onSave, onClose}: Props) => {
    const [name, setName] = useState(defaultName);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState<string | null>(null);

    useEscapeKey(onClose, !saving);

    const finish = async (skip: boolean) => {
        if (saving) return;
        if (!skip && !name.trim()) {
            setError("Введите название или нажмите «Пропустить».");
            return;
        }
        setSaving(true);
        setError(null);
        try {
            if (!skip) await onSave(name.trim());
            onClose();
        } catch (err) {
            console.error("[tree] не удалось сохранить название", err);
            setError("Не удалось сохранить название. Попробуйте ещё раз.");
        } finally {
            setSaving(false);
        }
    };

    return (
        <>
            <div className={styles.overlay} onClick={saving ? undefined : onClose}/>
            <div className={styles.window} role="dialog" aria-modal="true">
                <header className={styles.header}>
                    <div className={styles.titleInfo}>
                        <h3 className={styles.title}>Название дерева</h3>
                        <div className={styles.subtitle}>
                            Так дерево будет называться в шапке связанных документов.
                        </div>
                    </div>
                    <button
                        type="button"
                        className={styles.closeX}
                        onClick={() => void finish(true)}
                        disabled={saving}
                        aria-label="Закрыть"
                    >
                        ✕
                    </button>
                </header>

                <div className={styles.body}>
                    <label className={styles.label} htmlFor="tree-name-input">Название</label>
                    <input
                        id="tree-name-input"
                        autoFocus
                        className={styles.input}
                        value={name}
                        maxLength={255}
                        placeholder="Например: Дисциплинарное дело №12"
                        disabled={saving}
                        onChange={e => setName(e.target.value)}
                        onKeyDown={e => {
                            if (e.key === "Enter") {
                                e.preventDefault();
                                void finish(false);
                            }
                        }}
                    />
                    {error && <div className={styles.error}>{error}</div>}
                </div>

                <footer className={styles.actions}>
                    <button
                        type="button"
                        className={styles.skipBtn}
                        onClick={() => void finish(true)}
                        disabled={saving}
                    >
                        Пропустить
                    </button>
                    <button
                        type="button"
                        className={styles.saveBtn}
                        onClick={() => void finish(false)}
                        disabled={saving}
                    >
                        {saving ? "Сохранение…" : "Сохранить"}
                    </button>
                </footer>
            </div>
        </>
    );
};

export default TreeNameModal;
