// Copyright (c) 2026 «Мост» RU-fork. SPDX-License-Identifier: AGPL-3.0

package ldap

import (
	"net/http"
	"strings"

	ldap "github.com/go-ldap/ldap/v3"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/shared/request"
)

func groupFilter(s *model.LdapSettings) string {
	if f := derefString(s.GroupFilter); strings.TrimSpace(f) != "" {
		return f
	}
	return "(objectClass=group)"
}

func groupIDAttribute(s *model.LdapSettings) string {
	if a := derefString(s.GroupIdAttribute); a != "" {
		return a
	}
	return "objectSid"
}

func groupDisplayNameAttribute(s *model.LdapSettings) string {
	if a := derefString(s.GroupDisplayNameAttribute); a != "" {
		return a
	}
	return "cn"
}

// mapGroup превращает LDAP-запись группы в model.Group.
func mapGroup(s *model.LdapSettings, entry *ldap.Entry) *model.Group {
	id := entryAttr(entry, groupIDAttribute(s))
	if id == "" {
		id = entry.DN // fallback: различаем группы хотя бы по DN
	}
	displayName := entryAttr(entry, groupDisplayNameAttribute(s))
	if displayName == "" {
		displayName = id
	}
	name := strings.ToLower(displayName)
	return &model.Group{
		Name:        &name,
		DisplayName: displayName,
		RemoteId:    &id,
		Source:      model.GroupSourceLdap,
		DeleteAt:    0,
	}
}

// searchGroups ищет группы (постранично в каталоге) и применяет опции Q.
// Опции IsLinked/IsConfigured требуют БД и применяются вышележащим кодом.
func (l *LDAP) searchGroups(rctx request.CTX, s *model.LdapSettings, opts model.LdapGroupSearchOpts) ([]*model.Group, *model.AppError) {
	conn, err := newBoundConn(rctx, s)
	if err != nil {
		return nil, l.appErr("searchGroups", "ent.ldap.app_error", http.StatusBadGateway, err)
	}
	defer conn.Close()

	filter := groupFilter(s)
	if opts.Q != "" {
		filter = "(&" + filter + "(" + ldap.EscapeFilter(groupDisplayNameAttribute(s)) + "=*" + ldap.EscapeFilter(opts.Q) + "*))"
	}

	entries, err := searchEntries(conn, s, *s.BaseDN, filter, groupAttributes(s))
	if err != nil {
		return nil, l.appErr("searchGroups", "ent.ldap.app_error", http.StatusBadGateway, err)
	}

	groups := make([]*model.Group, 0, len(entries))
	for _, e := range entries {
		groups = append(groups, mapGroup(s, e))
	}
	return groups, nil
}

// GetGroup возвращает группу каталога по её идентификатору
// (GroupIdAttribute, обычно objectSid).
func (l *LDAP) GetGroup(rctx request.CTX, groupUID string) (*model.Group, *model.AppError) {
	s := l.settings()

	conn, err := newBoundConn(rctx, s)
	if err != nil {
		return nil, l.appErr("GetGroup", "ent.ldap.app_error", http.StatusBadGateway, err)
	}
	defer conn.Close()

	filter := "(&" + groupFilter(s) + "(" + ldap.EscapeFilter(groupIDAttribute(s)) + "=" + ldap.EscapeFilter(groupUID) + "))"
	entries, err := searchEntries(conn, s, *s.BaseDN, filter, groupAttributes(s))
	if err != nil {
		return nil, l.appErr("GetGroup", "ent.ldap.app_error", http.StatusBadGateway, err)
	}
	if len(entries) == 0 {
		return nil, l.appErr("GetGroup", "app.group.get.app_error", http.StatusNotFound, nil)
	}
	return mapGroup(s, entries[0]), nil
}

// GetAllGroupsPage возвращает страницу списка групп (для System Console:
// привязка групп LDAP к командам/каналам).
func (l *LDAP) GetAllGroupsPage(rctx request.CTX, page int, perPage int, opts model.LdapGroupSearchOpts) ([]*model.Group, int, *model.AppError) {
	s := l.settings()

	all, appErr := l.searchGroups(rctx, s, opts)
	if appErr != nil {
		return nil, 0, appErr
	}

	total := len(all)
	start := page * perPage
	if start >= total {
		return []*model.Group{}, total, nil
	}
	end := start + perPage
	if end > total {
		end = total
	}
	return all[start:end], total, nil
}
