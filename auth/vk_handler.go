package main

import (
	"crypto/subtle"
	"errors"
	"log"
	"net/http"
)

func (a *App) callback(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Provider != "vk" {
		a.renderError(w, http.StatusNotFound, "Вход через VK ID отключён.")
		return
	}

	q := r.URL.Query()
	if vkErr := q.Get("error"); vkErr != "" {
		desc := q.Get("error_description")
		if desc == "" {
			desc = vkErr
		}
		a.renderError(w, http.StatusBadRequest, "VK ID отклонил вход: "+desc)
		return
	}

	st, ok := a.currentState(r)
	a.clearState(w)
	if !ok {
		a.renderError(w, http.StatusBadRequest, "Сессия входа истекла. Попробуйте войти снова.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(st.State), []byte(q.Get("state"))) != 1 {
		a.renderError(w, http.StatusBadRequest, "Некорректный параметр state. Попробуйте войти снова.")
		return
	}

	code := q.Get("code")
	if code == "" {
		a.renderError(w, http.StatusBadRequest, "VK ID не вернул код авторизации.")
		return
	}

	accessToken, err := a.exchangeVKCode(r.Context(), code, q.Get("device_id"), st.Verifier)
	if err != nil {
		log.Printf("VK token exchange failed: %v", err)
		a.renderError(w, http.StatusBadGateway, "Не удалось завершить вход через VK ID. Попробуйте ещё раз.")
		return
	}

	user, err := a.fetchVKUser(r.Context(), accessToken)
	if err != nil {
		log.Printf("VK user_info failed: %v", err)
		a.renderError(w, http.StatusBadGateway, "Не удалось получить данные профиля VK ID. Попробуйте ещё раз.")
		return
	}

	if err := a.linkVKUser(r.Context(), &user); err != nil {
		if errors.Is(err, errEmployeeNotFound) {
			log.Printf("VK user %s is not linked to employee_directory", user.VKID)
			a.renderError(w, http.StatusForbidden, "Ваш VK ID не привязан к сотруднику. Обратитесь к администратору.")
			return
		}
		log.Printf("employee_directory lookup failed for VK user %s: %v", user.VKID, err)
		a.renderError(w, http.StatusBadGateway, "Не удалось проверить сотрудника. Попробуйте позже.")
		return
	}

	a.completeLogin(w, r, user, st.Redirect)
}
