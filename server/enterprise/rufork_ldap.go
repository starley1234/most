// Copyright (c) 2026 «Мост» RU-fork. SPDX-License-Identifier: AGPL-3.0

//go:build !enterprise && !sourceavailable

package enterprise

// RU-fork («Мост»): подключаем свободную реализацию LDAP/AD-интеграции
// (server/channels/ldap) в обычной community-сборке. Пакет регистрирует себя
// в init() через app.RegisterLdapInterface / RegisterJobsLdapSyncInterface /
// platform.RegisterLdapDiagnosticInterface.
//
// В сборках с build-тегами enterprise/sourceavailable работает проприетарный
// модуль github.com/mattermost/enterprise (external_imports.go), и этот файл
// из компиляции исключён — конфликтов реализации нет.
import (
	// Регистрация LDAP-драйвера форка «Мост».
	_ "github.com/mattermost/mattermost/server/v8/channels/ldap"
)
