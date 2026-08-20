// Copyright (c) 2026 «Мост» RU-fork. SPDX-License-Identifier: AGPL-3.0
//
// Package ldap — свободная (лицензионно чистая) реализация LDAP/AD-интеграции
// для форка «Мост», заменяющая проприетарный модуль
// github.com/mattermost/enterprise/ldap.
//
// Как это работает:
//
//  1. В открытой части Mattermost весь LDAP-каркас уже есть: интерфейс
//     einterfaces.LdapInterface, конфигурация model.LdapSettings, job
//     синхронизации, REST API (/api/v4/ldap/*) и System Console.
//  2. Реализация драйвера «проприетарцы» подключаются через регистрацию:
//     app.RegisterLdapInterface / app.RegisterJobsLdapSyncInterface /
//     platform.RegisterLdapDiagnosticInterface (см. channels/app/enterprise.go).
//  3. Этот пакет регистрирует себя в init() и поэтому работает в обычной
//     community-сборке без build-тега enterprise. Импорт выполняется из
//     server/enterprise/rufork_ldap.go (только для сборок !enterprise).
//
// Статус: первая рабочая версия (логин, JIT-создание пользователей,
// синхронизация профилей, группы, диагностика, фото из AD). Перед
// промышленной эксплуатацией прогнать на стенде с реальным AD/FreeIPA:
// go test ./channels/ldap/... && go build ./cmd/mattermost
package ldap

import (
	"github.com/mattermost/mattermost/server/public/model"
	app "github.com/mattermost/mattermost/server/v8/channels/app"
	platform "github.com/mattermost/mattermost/server/v8/channels/app/platform"
	"github.com/mattermost/mattermost/server/v8/einterfaces"
	ejobs "github.com/mattermost/mattermost/server/v8/einterfaces/jobs"
)

// LDAP реализует einterfaces.LdapInterface поверх go-ldap/ldap/v3.
type LDAP struct {
	*app.App
}

// NewLdapInterface — фабрика, регистрируемая в app.RegisterLdapInterface.
func NewLdapInterface(a *app.App) einterfaces.LdapInterface {
	return &LDAP{App: a}
}

// NewLdapSyncJobs — фабрика worker'а и планировщика периодической
// синхронизации (model.JobTypeLdapSync), регистрируется через
// app.RegisterJobsLdapSyncInterface.
func NewLdapSyncJobs(a *app.App) ejobs.LdapSyncInterface {
	return &ldapSyncJobs{App: a}
}

func init() {
	app.RegisterLdapInterface(NewLdapInterface)
	app.RegisterJobsLdapSyncInterface(NewLdapSyncJobs)
	platform.RegisterLdapDiagnosticInterface(NewLdapDiagnostic)
}

// Страховка на случай дрейфа сигнатур: если einterfaces изменится,
// ошибка всплывёт при компиляции, а не в рантайме.
var (
	_ einterfaces.LdapInterface           = (*LDAP)(nil)
	_ einterfaces.LdapDiagnosticInterface = (*ldapDiagnostic)(nil)
	_ ejobs.LdapSyncInterface             = (*ldapSyncJobs)(nil)
)

// settings возвращает текущий раздел LdapSettings конфигурации.
func (l *LDAP) settings() *model.LdapSettings {
	return l.Config().LdapSettings
}
