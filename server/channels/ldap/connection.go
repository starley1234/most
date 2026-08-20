// Copyright (c) 2026 «Мост» RU-fork. SPDX-License-Identifier: AGPL-3.0

package ldap

import (
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	ldap "github.com/go-ldap/ldap/v3"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/shared/mlog"
	"github.com/mattermost/mattermost/server/public/shared/request"
)

const (
	defaultQueryTimeoutSeconds = 60
	defaultMaxPageSize         = 1000
)

// ldapTimeout возвращает таймаут LDAP-запросов из конфигурации.
func ldapTimeout(s *model.LdapSettings) time.Duration {
	sec := defaultQueryTimeoutSeconds
	if s.QueryTimeout != nil && *s.QueryTimeout > 0 {
		sec = *s.QueryTimeout
	}
	return time.Duration(sec) * time.Second
}

// maxPageSize возвращает размер страницы постраничного поиска.
func maxPageSize(s *model.LdapSettings) uint32 {
	if s.MaxPageSize != nil && *s.MaxPageSize > 0 {
		return uint32(*s.MaxPageSize)
	}
	return defaultMaxPageSize
}

// ldapAddr собирает адрес сервера из настроек.
func ldapAddr(s *model.LdapSettings) string {
	port := 389
	if s.LdapPort != nil && *s.LdapPort > 0 {
		port = *s.LdapPort
	}
	if useTLS(s) {
		port = 636
		if s.LdapPort != nil && *s.LdapPort > 0 {
			port = *s.LdapPort
		}
	}
	return net.JoinHostPort(*s.LdapServer, strconv.Itoa(port))
}

func useTLS(s *model.LdapSettings) bool {
	return strings.EqualFold(derefString(s.ConnectionSecurity), "TLS")
}

func useStartTLS(s *model.LdapSettings) bool {
	return strings.EqualFold(derefString(s.ConnectionSecurity), "StartTLS")
}

// tlsConfigFor собирает TLS-конфигурацию: проверка сертификата сервера
// (внутренний CA должен быть в системном хранилище) и опциональный
// клиентский сертификат (mTLS) из PublicCertificateFile/PrivateKeyFile.
func tlsConfigFor(rctx request.CTX, s *model.LdapSettings) *tls.Config {
	cfg := &tls.Config{
		InsecureSkipVerify: derefBool(s.SkipCertificateVerification), //nolint:gosec // настраивается администратором
	}
	certFile := derefString(s.PublicCertificateFile)
	keyFile := derefString(s.PrivateKeyFile)
	if certFile != "" && keyFile != "" {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			logWarn(rctx, "ldap: не удалось загрузить клиентский сертификат", err)
		} else {
			cfg.Certificates = []tls.Certificate{cert}
		}
	}
	return cfg
}

// dial устанавливает соединение с LDAP-сервером по настройкам s
// (TLS/StartTLS/без шифрования) и применяет таймаут запросов.
func dial(rctx request.CTX, s *model.LdapSettings) (*ldap.Conn, error) {
	addr := ldapAddr(s)
	timeout := ldapTimeout(s)

	var conn *ldap.Conn
	var err error
	switch {
	case useTLS(s):
		conn, err = ldap.DialURL("ldaps://"+addr,
			ldap.DialWithTLSConfig(tlsConfigFor(rctx, s)),
			ldap.DialWithDialer(&net.Dialer{Timeout: timeout}))
	default:
		conn, err = ldap.DialURL("ldap://"+addr,
			ldap.DialWithDialer(&net.Dialer{Timeout: timeout}))
		if err == nil && useStartTLS(s) {
			if startErr := conn.StartTLS(tlsConfigFor(rctx, s)); startErr != nil {
				conn.Close()
				return nil, fmt.Errorf("ldap: StartTLS: %w", startErr)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	conn.SetTimeout(timeout)
	return conn, nil
}

// bindAdmin выполняет служебный bind (или анонимный, если учётка не задана).
func bindAdmin(rctx request.CTX, conn *ldap.Conn, s *model.LdapSettings) error {
	username := derefString(s.BindUsername)
	if username == "" {
		return nil // анонимная привязка
	}
	if err := conn.Bind(username, derefString(s.BindPassword)); err != nil {
		logWarn(rctx, "ldap: ошибка служебного bind", err)
		return err
	}
	return nil
}

// newBoundConn — соединение + служебный bind. Не забудьте defer Close().
func newBoundConn(rctx request.CTX, s *model.LdapSettings) (*ldap.Conn, error) {
	conn, err := dial(rctx, s)
	if err != nil {
		return nil, err
	}
	if err := bindAdmin(rctx, conn, s); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// searchEntries выполняет постраничный поиск (RFC 2696) и возвращает все записи.
func searchEntries(conn *ldap.Conn, s *model.LdapSettings, baseDN, filter string, attributes []string) ([]*ldap.Entry, error) {
	var result []*ldap.Entry
	paging := ldap.NewControlPaging(maxPageSize(s))

	for {
		req := ldap.NewSearchRequest(
			baseDN,
			ldap.ScopeWholeSubtree,
			ldap.NeverDerefAliases,
			0, // без ограничения размера (страницы рулят)
			int(ldapTimeout(s).Seconds()),
			false,
			filter,
			attributes,
			[]ldap.Control{paging},
		)
		res, err := conn.Search(req)
		if err != nil {
			return result, err
		}
		result = append(result, res.Entries...)

		ctrl := ldap.FindControl(res.Controls, ldap.ControlTypePaging)
		if ctrl == nil {
			break
		}
		pagingCtrl, ok := ctrl.(*ldap.ControlPaging)
		if !ok || len(pagingCtrl.Cookie) == 0 {
			break
		}
		paging.SetCookie(pagingCtrl.Cookie)
	}
	return result, nil
}

// filterWith подставляет искомое значение в фильтр:
//   - если в фильтре есть плейсхолдер {0} — заменяем его (как в upstream);
//   - иначе — объединяем фильтр с условием (attr=value) через «и»;
//   - пустой фильтр — только условие (attr=value).
func filterWith(filter, attr, value string) string {
	escaped := ldap.EscapeFilter(value)
	if strings.Contains(filter, "{0}") {
		return strings.ReplaceAll(filter, "{0}", escaped)
	}
	cond := "(" + ldap.EscapeFilter(attr) + "=" + escaped + ")"
	if strings.TrimSpace(filter) == "" {
		return cond
	}
	return "(&" + filter + cond + ")"
}

// entryAttr читает атрибут без учёта регистра имени атрибута
// (AD отдаёт то camelCase, то lower case).
func entryAttr(entry *ldap.Entry, name string) string {
	if name == "" {
		return ""
	}
	return entry.GetEqualFoldAttributeValue(name)
}

// userAttributes — список атрибутов, нужных для маппинга пользователя.
func userAttributes(s *model.LdapSettings) []string {
	return uniqueNonEmpty(
		derefString(s.IdAttribute),
		derefString(s.UsernameAttribute),
		derefString(s.EmailAttribute),
		derefString(s.FirstNameAttribute),
		derefString(s.LastNameAttribute),
		derefString(s.NicknameAttribute),
		derefString(s.LoginIdAttribute),
		derefString(s.PositionAttribute),
		derefString(s.PictureAttribute),
	)
}

// groupAttributes — список атрибутов для групп.
func groupAttributes(s *model.LdapSettings) []string {
	return uniqueNonEmpty(
		derefString(s.GroupIdAttribute),
		derefString(s.GroupDisplayNameAttribute),
	)
}

func uniqueNonEmpty(values ...string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func derefBool(p *bool) bool {
	return p != nil && *p
}

func derefInt(p *int, fallback int) int {
	if p == nil || *p == 0 {
		return fallback
	}
	return *p
}

// logWarn/logError — обёртки, чтобы не таскать mlog-типы по всем файлам.
func mlogErr(err error) mlog.Field {
	return mlog.Err(err)
}

func logWarn(rctx request.CTX, msg string, err error) {
	if rctx != nil {
		rctx.Logger().Warn(msg, mlogErr(err))
	}
}

func logError(rctx request.CTX, msg string, err error) {
	if rctx != nil {
		rctx.Logger().Error(msg, mlogErr(err))
	}
}
