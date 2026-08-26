// Copyright (c) 2026 «Мост» RU-fork. SPDX-License-Identifier: AGPL-3.0

package ldap

import (
	"net/http"
	"strings"

	ldap "github.com/go-ldap/ldap/v3"

	"github.com/mattermost/mattermost/server/public/model"
	platform "github.com/mattermost/mattermost/server/v8/channels/app/platform"
	"github.com/mattermost/mattermost/server/v8/einterfaces"
	"github.com/mattermost/mattermost/server/public/shared/request"
)

// ldapDiagnostic реализует einterfaces.LdapDiagnosticInterface — кнопки
// «Проверить соединение» и диагностика в System Console.
type ldapDiagnostic struct {
	ps *platform.PlatformService
}

// NewLdapDiagnostic — фабрика, регистрируется через
// platform.RegisterLdapDiagnosticInterface (см. init в ldap.go).
func NewLdapDiagnostic(ps *platform.PlatformService) einterfaces.LdapDiagnosticInterface {
	return &ldapDiagnostic{ps: ps}
}

// RunTest проверяет текущие настройки: соединение + служебный bind + поиск.
func (d *ldapDiagnostic) RunTest(rctx request.CTX) *model.AppError {
	return d.RunTestConnection(rctx, *d.ps.Config().LdapSettings)
}

// RunTestConnection проверяет произвольные настройки (форма System Console
// позволяет проверить до сохранения конфига).
func (d *ldapDiagnostic) RunTestConnection(rctx request.CTX, settings model.LdapSettings) *model.AppError {
	s := &settings
	conn, err := newBoundConn(rctx, s)
	if err != nil {
		return model.NewAppError("RunTestConnection", "ent.ldap.connection.test_failed", nil, err.Error(), http.StatusBadGateway)
	}
	defer conn.Close()

	filter := derefString(s.UserFilter)
	if strings.TrimSpace(filter) == "" {
		filter = "(objectClass=*)"
	}
	req := ldap.NewSearchRequest(
		*s.BaseDN,
		ldap.ScopeWholeSubtree,
		ldap.NeverDerefAliases,
		1, // достаточно одной записи
		int(ldapTimeout(s).Seconds()),
		false,
		filter,
		userAttributes(s),
		nil,
	)
	if _, err := conn.Search(req); err != nil {
		return model.NewAppError("RunTestConnection", "ent.ldap.connection.test_failed", nil, err.Error(), http.StatusBadGateway)
	}
	return nil
}

// GetVendorNameAndVendorVersion определяет сервер каталога через root DSE.
func (d *ldapDiagnostic) GetVendorNameAndVendorVersion(rctx request.CTX) (string, string, error) {
	s := d.ps.Config().LdapSettings
	conn, err := dial(rctx, s)
	if err != nil {
		return "", "", err
	}
	defer conn.Close()
	if err := bindAdmin(rctx, conn, s); err != nil {
		return "", "", err
	}

	req := ldap.NewSearchRequest(
		"",
		ldap.ScopeBaseObject,
		ldap.NeverDerefAliases,
		0, 0, false,
		"(objectClass=*)",
		[]string{"vendorName", "vendorVersion"},
		nil,
	)
	res, err := conn.Search(req)
	if err != nil || len(res.Entries) == 0 {
		return "unknown", "unknown", err
	}
	name := res.Entries[0].GetEqualFoldAttributeValue("vendorName")
	version := res.Entries[0].GetEqualFoldAttributeValue("vendorVersion")
	if name == "" {
		name = "unknown" // MS AD не публикует vendorName
	}
	if version == "" {
		version = "unknown"
	}
	return name, version, nil
}

// RunTestDiagnostics собирает статистику по фильтрам/атрибутам —
// помогает найти опечатки в маппинге атрибутов AD.
func (d *ldapDiagnostic) RunTestDiagnostics(rctx request.CTX, testType model.LdapDiagnosticTestType, settings model.LdapSettings) ([]model.LdapDiagnosticResult, *model.AppError) {
	s := &settings
	conn, err := newBoundConn(rctx, s)
	if err != nil {
		return nil, model.NewAppError("RunTestDiagnostics", "ent.ldap.connection.test_failed", nil, err.Error(), http.StatusBadGateway)
	}
	defer conn.Close()

	switch testType {
	case model.LdapDiagnosticTestTypeFilters:
		return diagnoseFilters(rctx, conn, s), nil
	case model.LdapDiagnosticTestTypeAttributes:
		return diagnoseAttributes(rctx, conn, s), nil
	case model.LdapDiagnosticTestTypeGroupAttributes:
		return diagnoseGroupAttributes(rctx, conn, s), nil
	default:
		return nil, model.NewAppError("RunTestDiagnostics", "ent.ldap.connection.test_failed", nil, "неизвестный тип теста: "+string(testType), http.StatusBadRequest)
	}
}

func diagnoseFilters(rctx request.CTX, conn *ldap.Conn, s *model.LdapSettings) []model.LdapDiagnosticResult {
	var results []model.LdapDiagnosticResult
	test := func(name, filter string) {
		result := model.LdapDiagnosticResult{TestName: name, TestValue: filter}
		if strings.TrimSpace(filter) == "" {
			result.Error = "фильтр не задан"
			results = append(results, result)
			return
		}
		entries, err := searchEntries(conn, s, *s.BaseDN, filter, nil)
		if err != nil {
			result.Error = err.Error()
		} else {
			result.TotalCount = len(entries)
			result.EntriesWithValue = len(entries)
			result.Message = "ok"
		}
		results = append(results, result)
	}
	test("UserFilter", derefString(s.UserFilter))
	test("GuestFilter", derefString(s.GuestFilter))
	test("AdminFilter", derefString(s.AdminFilter))
	test("GroupFilter", groupFilter(s))
	return results
}

func diagnoseAttributes(rctx request.CTX, conn *ldap.Conn, s *model.LdapSettings) []model.LdapDiagnosticResult {
	entries, err := searchEntries(conn, s, *s.BaseDN, derefString(s.UserFilter), nil)
	if err != nil {
		return []model.LdapDiagnosticResult{{TestName: "UserFilter", Error: err.Error()}}
	}

	attrs := map[string]string{
		"IdAttribute":       derefString(s.IdAttribute),
		"UsernameAttribute": derefString(s.UsernameAttribute),
		"EmailAttribute":    derefString(s.EmailAttribute),
		"LoginIdAttribute":  derefString(s.LoginIdAttribute),
		"FirstNameAttribute": derefString(s.FirstNameAttribute),
		"LastNameAttribute":  derefString(s.LastNameAttribute),
		"NicknameAttribute":  derefString(s.NicknameAttribute),
		"PositionAttribute":  derefString(s.PositionAttribute),
		"PictureAttribute":   derefString(s.PictureAttribute),
	}

	var results []model.LdapDiagnosticResult
	for name, attr := range attrs {
		if attr == "" {
			continue
		}
		result := model.LdapDiagnosticResult{TestName: name, TestValue: attr, TotalCount: len(entries)}
		filled, samples := countFilled(entries, attr)
		result.EntriesWithValue = filled
		if filled == 0 {
			result.Error = "ни у одной записи нет значения"
		} else {
			result.Message = "ok"
		}
		result.SampleResults = samples
		results = append(results, result)
	}
	return results
}

func diagnoseGroupAttributes(rctx request.CTX, conn *ldap.Conn, s *model.LdapSettings) []model.LdapDiagnosticResult {
	entries, err := searchEntries(conn, s, *s.BaseDN, groupFilter(s), nil)
	if err != nil {
		return []model.LdapDiagnosticResult{{TestName: "GroupFilter", Error: err.Error()}}
	}

	var results []model.LdapDiagnosticResult
	for name, attr := range map[string]string{
		"GroupIdAttribute":          groupIDAttribute(s),
		"GroupDisplayNameAttribute": groupDisplayNameAttribute(s),
	} {
		result := model.LdapDiagnosticResult{TestName: name, TestValue: attr, TotalCount: len(entries)}
		filled, samples := countFilled(entries, attr)
		result.EntriesWithValue = filled
		if filled == 0 {
			result.Error = "ни у одной группы нет значения"
		} else {
			result.Message = "ok"
		}
		result.SampleResults = samples
		results = append(results, result)
	}
	return results
}

// countFilled считает записи с непустым атрибутом и собирает образцы.
func countFilled(entries []*ldap.Entry, attr string) (int, []model.LdapSampleEntry) {
	filled := 0
	samples := make([]model.LdapSampleEntry, 0, 5)
	for _, e := range entries {
		if entryAttr(e, attr) == "" {
			continue
		}
		filled++
		if len(samples) < 5 {
			samples = append(samples, model.LdapSampleEntry{
				DN:      e.DN,
				Username: entryAttr(e, attr),
			})
		}
	}
	return filled, samples
}
