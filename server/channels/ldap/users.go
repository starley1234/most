// Copyright (c) 2026 «Мост» RU-fork. SPDX-License-Identifier: AGPL-3.0

package ldap

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"

	ldap "github.com/go-ldap/ldap/v3"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/shared/request"
)

// loginAttribute — атрибут, по которому ищут пользователя при вводе логина
// (по умолчанию совпадает с UsernameAttribute, как в upstream).
func loginAttribute(s *model.LdapSettings) string {
	if v := derefString(s.LoginIdAttribute); v != "" {
		return v
	}
	return derefString(s.UsernameAttribute)
}

// mapUser превращает LDAP-запись в model.User (без записи в БД).
func (l *LDAP) mapUser(rctx request.CTX, s *model.LdapSettings, entry *ldap.Entry) (*model.User, error) {
	id := entryAttr(entry, derefString(s.IdAttribute))
	username := entryAttr(entry, derefString(s.UsernameAttribute))
	if id == "" || username == "" {
		return nil, fmt.Errorf("ldap: запись %s без обязательных атрибутов %s/%s",
			entry.DN, derefString(s.IdAttribute), derefString(s.UsernameAttribute))
	}

	email := entryAttr(entry, derefString(s.EmailAttribute))
	if email == "" {
		// У некоторых аккаунтов AD нет mail — генерируем служебный адрес,
		// иначе Mattermost не позволит создать пользователя.
		email = strings.ToLower(username) + "@ldap.invalid"
		logWarn(rctx, "ldap: у пользователя "+username+" нет атрибута "+derefString(s.EmailAttribute)+", использован служебный email", nil)
	}

	user := &model.User{
		Username:      username,
		Email:         strings.ToLower(email),
		FirstName:     entryAttr(entry, derefString(s.FirstNameAttribute)),
		LastName:      entryAttr(entry, derefString(s.LastNameAttribute)),
		Nickname:      entryAttr(entry, derefString(s.NicknameAttribute)),
		Position:      entryAttr(entry, derefString(s.PositionAttribute)),
		AuthData:      &id,
		AuthService:   model.UserAuthServiceLdap,
		EmailVerified: true, // адрес пришёл из доверенного каталога
	}
	return user, nil
}

func (l *LDAP) appErr(where, id string, status int, err error) *model.AppError {
	appErr := model.NewAppError(where, id, nil, "", status)
	if err != nil {
		return appErr.Wrap(err)
	}
	return appErr
}

// findEntryBy ищет одну запись по условию (attr = value) с учётом UserFilter.
func (l *LDAP) findEntryBy(rctx request.CTX, s *model.LdapSettings, attr, value string) (*ldap.Entry, error) {
	conn, err := newBoundConn(rctx, s)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	filter := filterWith(derefString(s.UserFilter), attr, value)
	entries, err := searchEntries(conn, s, *s.BaseDN, filter, userAttributes(s))
	if err != nil {
		return nil, err
	}
	switch len(entries) {
	case 0:
		return nil, nil
	case 1:
		return entries[0], nil
	default:
		return nil, fmt.Errorf("ldap: фильтр %s вернул %d записей (ожидалась одна)", filter, len(entries))
	}
}

// GetUser ищет пользователя по логину (LoginIdAttribute) и возвращает его
// LDAP-отображение. Вызывается из GetUserForLogin до наличия локальной учётной
// записи — поэтому создание здесь не выполняется (это делает DoLogin).
func (l *LDAP) GetUser(rctx request.CTX, id string) (*model.User, *model.AppError) {
	s := l.settings()
	entry, err := l.findEntryBy(rctx, s, loginAttribute(s), id)
	if err != nil {
		return nil, l.appErr("GetUser", "ent.ldap.app_error", http.StatusBadGateway, err)
	}
	if entry == nil {
		return nil, l.appErr("GetUser", "ent.ldap.do_login.invalid_id", http.StatusUnauthorized, nil)
	}
	user, err := l.mapUser(rctx, s, entry)
	if err != nil {
		return nil, l.appErr("GetUser", "ent.ldap.do_login.invalid_id", http.StatusUnauthorized, err)
	}
	return user, nil
}

// GetLDAPUserForMMUser возвращает LDAP-отображение существующего локального
// пользователя (поиск по его AuthData) вместе со значением IdAttribute.
func (l *LDAP) GetLDAPUserForMMUser(rctx request.CTX, mmUser *model.User) (*model.User, string, *model.AppError) {
	if mmUser.AuthData == nil {
		return nil, "", l.appErr("GetLDAPUserForMMUser", "ent.ldap.do_login.invalid_id", http.StatusBadRequest, nil)
	}
	s := l.settings()
	entry, err := l.findEntryBy(rctx, s, derefString(s.IdAttribute), *mmUser.AuthData)
	if err != nil {
		return nil, "", l.appErr("GetLDAPUserForMMUser", "ent.ldap.app_error", http.StatusBadGateway, err)
	}
	if entry == nil {
		return nil, "", l.appErr("GetLDAPUserForMMUser", "ent.ldap.do_login.invalid_id", http.StatusNotFound, nil)
	}
	user, err := l.mapUser(rctx, s, entry)
	if err != nil {
		return nil, "", l.appErr("GetLDAPUserForMMUser", "ent.ldap.do_login.invalid_id", http.StatusInternalServerError, err)
	}
	return user, entryAttr(entry, derefString(s.IdAttribute)), nil
}

// GetUserAttributes возвращает указанные «сырые» атрибуты записи пользователя.
func (l *LDAP) GetUserAttributes(rctx request.CTX, id string, attributes []string) (map[string]string, *model.AppError) {
	s := l.settings()
	entry, err := l.findEntryBy(rctx, s, derefString(s.IdAttribute), id)
	if err != nil {
		return nil, l.appErr("GetUserAttributes", "ent.ldap.app_error", http.StatusBadGateway, err)
	}
	if entry == nil {
		return nil, l.appErr("GetUserAttributes", "ent.ldap.do_login.invalid_id", http.StatusNotFound, nil)
	}
	out := make(map[string]string, len(attributes))
	for _, a := range attributes {
		out[a] = entryAttr(entry, a)
	}
	return out, nil
}

// DoLogin проверяет учётные данные (bind от имени пользователя) и при первом
// успешном входе создаёт локальную учётную запись (JIT-provisioning).
// Договорённость с вызывающим кодом (channels/app/authentication.go): id —
// значение IdAttribute (AuthData), а возвращаемый пользователь обязан
// существовать в БД после успешного вызова.
func (l *LDAP) DoLogin(rctx request.CTX, id, password string) (*model.User, *model.AppError) {
	s := l.settings()

	// Пустой пароль не допускаем: некоторые серверы выполняют
	// «unauthenticated bind» и считают его успехом.
	if password == "" {
		return nil, l.appErr("DoLogin", "ent.ldap.do_login.invalid_password.app_error", http.StatusUnauthorized, nil)
	}

	entry, err := l.findEntryBy(rctx, s, derefString(s.IdAttribute), id)
	if err != nil {
		return nil, l.appErr("DoLogin", "ent.ldap.app_error", http.StatusBadGateway, err)
	}
	if entry == nil {
		return nil, l.appErr("DoLogin", "ent.ldap.do_login.invalid_id", http.StatusUnauthorized, nil)
	}

	// Проверка пароля: отдельное соединение и bind DN'ом пользователя.
	userConn, err := dial(rctx, s)
	if err != nil {
		return nil, l.appErr("DoLogin", "ent.ldap.app_error", http.StatusBadGateway, err)
	}
	defer userConn.Close()
	if err := userConn.Bind(entry.DN, password); err != nil {
		if ldap.IsErrorWithResult(err) && ldap.GetLDAPErrorCode(err) == ldap.LDAPResultInvalidCredentials {
			return nil, l.appErr("DoLogin", "ent.ldap.do_login.invalid_password.app_error", http.StatusUnauthorized, nil)
		}
		return nil, l.appErr("DoLogin", "ent.ldap.app_error", http.StatusBadGateway, err)
	}

	ldapUser, err := l.mapUser(rctx, s, entry)
	if err != nil {
		return nil, l.appErr("DoLogin", "ent.ldap.do_login.invalid_id", http.StatusUnauthorized, err)
	}

	// Существует ли уже локальная запись с этим AuthData?
	if existing, gErr := l.GetUserByAuth(ldapUser.AuthData, model.UserAuthServiceLdap); gErr == nil {
		return existing, nil
	}

	created, cErr := l.CreateUser(rctx, ldapUser)
	if cErr != nil {
		return nil, cErr
	}
	return created, nil
}

// CheckProviderAttributes возвращает имя поля, которое патч пытается изменить,
// хотя оно управляется LDAP, либо пустую строку.
// ВНИМАНИЕ: вызывается из App.CheckProviderAttributes — не делегировать туда!
func (l *LDAP) CheckProviderAttributes(rctx request.CTX, LS *model.LdapSettings, ouser *model.User, patch *model.UserPatch) string { //nolint:gocritic
	type fieldCheck struct {
		patchValue  *string
		current     string
		managedByLd bool
		name        string
	}

	checks := []fieldCheck{
		{patchValue: patch.FirstName, current: ouser.FirstName, managedByLd: derefString(LS.FirstNameAttribute) != "", name: "first name"},
		{patchValue: patch.LastName, current: ouser.LastName, managedByLd: derefString(LS.LastNameAttribute) != "", name: "last name"},
		{patchValue: patch.Nickname, current: ouser.Nickname, managedByLd: derefString(LS.NicknameAttribute) != "", name: "nickname"},
		{patchValue: patch.Email, current: ouser.Email, managedByLd: derefString(LS.EmailAttribute) != "", name: "email"},
		{patchValue: patch.Position, current: ouser.Position, managedByLd: derefString(LS.PositionAttribute) != "", name: "position"},
	}
	for _, c := range checks {
		if c.managedByLd && c.patchValue != nil && *c.patchValue != c.current {
			return c.name
		}
	}
	return ""
}

// SwitchToLdap привязывает существующую (например, email-) учётную запись
// к LDAP: проверяет пароль в каталоге и подменяет способ аутентификации.
func (l *LDAP) SwitchToLdap(rctx request.CTX, userID, ldapID, ldapPassword string) *model.AppError {
	s := l.settings()

	entry, err := l.findEntryBy(rctx, s, derefString(s.IdAttribute), ldapID)
	if err != nil {
		return l.appErr("SwitchToLdap", "ent.ldap.app_error", http.StatusBadGateway, err)
	}
	if entry == nil {
		return l.appErr("SwitchToLdap", "ent.ldap.do_login.invalid_id", http.StatusBadRequest, nil)
	}

	if ldapPassword == "" {
		return l.appErr("SwitchToLdap", "ent.ldap.do_login.invalid_password.app_error", http.StatusUnauthorized, nil)
	}
	conn, err := dial(rctx, s)
	if err != nil {
		return l.appErr("SwitchToLdap", "ent.ldap.app_error", http.StatusBadGateway, err)
	}
	defer conn.Close()
	if err := conn.Bind(entry.DN, ldapPassword); err != nil {
		return l.appErr("SwitchToLdap", "ent.ldap.do_login.invalid_password.app_error", http.StatusUnauthorized, err)
	}

	user, gErr := l.GetUser(userID)
	if gErr != nil {
		return gErr
	}

	newAuthData := entryAttr(entry, derefString(s.IdAttribute))
	email := strings.ToLower(entryAttr(entry, derefString(s.EmailAttribute)))
	if _, uErr := l.Srv().Store().User().UpdateAuthData(userID, model.UserAuthServiceLdap, &newAuthData, email, true); uErr != nil {
		return l.appErr("SwitchToLdap", "ent.ldap.do_login.invalid_id", http.StatusInternalServerError, uErr)
	}
	l.InvalidateCacheForUser(user.Id)
	return nil
}

// FirstLoginSync доводит профиль пользователя до актуального состояния LDAP
// при входе (используется, когда синхронизация включена).
func (l *LDAP) FirstLoginSync(rctx request.CTX, user *model.User) *model.AppError {
	s := l.settings()
	if !derefBool(s.EnableSync) || user.AuthData == nil {
		return nil
	}

	ldapUser, _, err := l.GetLDAPUserForMMUser(rctx, user)
	if err != nil {
		// Ошибка каталога не должна блокировать вход.
		logWarn(rctx, "ldap: FirstLoginSync не смог получить данные пользователя", err)
		return nil
	}

	changed := false
	if ldapUser.FirstName != user.FirstName {
		user.FirstName = ldapUser.FirstName
		changed = true
	}
	if ldapUser.LastName != user.LastName {
		user.LastName = ldapUser.LastName
		changed = true
	}
	if ldapUser.Nickname != user.Nickname {
		user.Nickname = ldapUser.Nickname
		changed = true
	}
	if ldapUser.Position != user.Position {
		user.Position = ldapUser.Position
		changed = true
	}
	if ldapUser.Email != user.Email && user.EmailVerified {
		user.Email = ldapUser.Email
		changed = true
	}
	if !changed {
		return nil
	}
	if _, uErr := l.UpdateUser(rctx, user, false); uErr != nil {
		logWarn(rctx, "ldap: FirstLoginSync не смог обновить профиль", uErr)
	}
	return nil
}

// UpdateProfilePictureIfNecessary переносит фото из каталога
// (thumbnailPhoto и т.п.) в профиль пользователя — один раз, пока
// пользователь не выставит своё фото (LastPictureUpdate == 0).
func (l *LDAP) UpdateProfilePictureIfNecessary(rctx request.CTX, user model.User, session model.Session) {
	s := l.settings()
	pictureAttr := derefString(s.PictureAttribute)
	if pictureAttr == "" || user.AuthData == nil || user.LastPictureUpdate != 0 {
		return
	}

	entry, err := l.findEntryBy(rctx, s, derefString(s.IdAttribute), *user.AuthData)
	if err != nil || entry == nil {
		return
	}
	raw := entry.GetRawAttributeValues(pictureAttr)
	if len(raw) == 0 || len(raw[0]) == 0 {
		return
	}
	if appErr := l.SetProfileImageFromFile(rctx, user.Id, bytes.NewReader(raw[0])); appErr != nil {
		logWarn(rctx, "ldap: не удалось установить фото из каталога для "+user.Id, appErr)
	}
	_ = session
}
