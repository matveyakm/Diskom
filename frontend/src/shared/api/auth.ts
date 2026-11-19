import {useQuery} from "@tanstack/react-query";
import {api} from "./AxiosClient";

export type AuthUser = {
    id: string;
    vk_id?: string;
    name: string;
    email?: string;
    avatar?: string;
    employee_id?: number;
    job?: string;
    role_group_id?: number;
    role_id?: number;
    role_group_name?: string;
};

export type AuthMeResponse = {
    user: AuthUser;
    provider: "mock" | "vk" | "email";
};

export const fetchMe = () => api.get<AuthMeResponse>("/auth/me");

export const useAuth = () => useQuery({
    queryKey: ["auth", "me"],
    queryFn: fetchMe,
    staleTime: 5 * 60 * 1000,
    retry: false,
});

export const loginUrl = (redirect = window.location.pathname + window.location.search) =>
    `/auth/login?rd=${encodeURIComponent(redirect)}`;

export const logout = () => {
    window.location.assign("/auth/logout");
};
