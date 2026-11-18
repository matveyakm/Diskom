import {useAuth} from "@/shared/api/auth";
import styles from "./ProfilePage.module.scss";

const ProfilePage = () => {
    const {data, isLoading, isError} = useAuth();
    const user = data?.user;

    if (isLoading) {
        return <div className={styles.state}>Загрузка профиля...</div>;
    }

    if (isError || !user) {
        return (
            <div className={styles.state}>
                <p>Не удалось получить данные профиля.</p>
                <a href="/auth/login">Войти</a>
            </div>
        );
    }

    const initials = user.name
        .split(/\s+/)
        .filter(Boolean)
        .map(part => part[0])
        .slice(0, 2)
        .join("")
        .toUpperCase() || "?";

    return (
        <div className={styles.page}>
            <section className={styles.card}>
                <header className={styles.header}>
                    {user.avatar ? (
                        <img className={styles.avatar} src={user.avatar} alt=""/>
                    ) : (
                        <div className={styles.avatar}>{initials}</div>
                    )}
                    <div className={styles.heading}>
                        <h1>{user.name}</h1>
                        <div className={styles.job}>{user.job ?? "Сотрудник"}</div>
                    </div>
                </header>

                <dl className={styles.details}>
                    <div>
                        <dt>Почта</dt>
                        <dd>{user.email || "не указана"}</dd>
                    </div>
                    <div>
                        <dt>Способ входа</dt>
                        <dd>{data.provider === "vk" ? "VK ID" : "Локальный вход (mock)"}</dd>
                    </div>
                    {user.vk_id && (
                        <div>
                            <dt>VK ID</dt>
                            <dd>{user.vk_id}</dd>
                        </div>
                    )}
                    {user.employee_id ? (
                        <div>
                            <dt>ID сотрудника</dt>
                            <dd>{user.employee_id}</dd>
                        </div>
                    ) : null}
                </dl>

                <a className={styles.logout} href="/auth/logout">Выйти из системы</a>
            </section>
        </div>
    );
};

export default ProfilePage;
