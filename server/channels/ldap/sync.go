// Copyright (c) 2026 «Мост» RU-fork. SPDX-License-Identifier: AGPL-3.0

package ldap

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/shared/mlog"
	"github.com/mattermost/mattermost/server/public/shared/request"
	app "github.com/mattermost/mattermost/server/v8/channels/app"
	"github.com/mattermost/mattermost/server/v8/channels/jobs"
	ejobs "github.com/mattermost/mattermost/server/v8/einterfaces/jobs"
)

// ldapSyncJobs реализует einterfaces/jobs.LdapSyncInterface:
// поставляет worker (исполнение) и scheduler (расписание) для
// model.JobTypeLdapSync. Регистрация — в init() (см. ldap.go).
type ldapSyncJobs struct {
	*app.App
}

// MakeWorker возвращает исполнителя задачи синхронизации.
func (j *ldapSyncJobs) MakeWorker() model.Worker {
	const workerName = "LdapSync"
	isEnabled := func(cfg *model.Config) bool {
		return *cfg.LdapSettings.EnableSync
	}
	execute := func(logger mlog.LoggerIFace, job *model.Job) error {
		defer j.Srv().Jobs.HandleJobPanic(logger, job)
		driver := NewLdapInterface(j.App).(*LDAP)
		return syncAllUsers(request.EmptyContext(logger), driver)
	}
	return jobs.NewSimpleWorker(workerName, j.Srv().Jobs, execute, isEnabled)
}

// MakeScheduler возвращает планировщик: период = LdapSettings.SyncIntervalMinutes
// (читается при старте; смена интервала требует перезапуск сервера).
func (j *ldapSyncJobs) MakeScheduler() ejobs.Scheduler {
	minutes := derefInt(j.Config().LdapSettings.SyncIntervalMinutes, 60)
	if minutes < 1 {
		minutes = 1
	}
	enabled := func(cfg *model.Config) bool {
		return *cfg.LdapSettings.EnableSync
	}
	return jobs.NewPeriodicScheduler(j.Srv().Jobs, model.JobTypeLdapSync, time.Duration(minutes)*time.Minute, enabled)
}

// StartSynchronizeJob создаёт задачу синхронизации (кнопка «Синхронизировать
// сейчас» в System Console, mmctl ldap sync, POST /api/v4/ldap/sync).
func (l *LDAP) StartSynchronizeJob(rctx request.CTX, waitForJobToFinish bool) (*model.Job, *model.AppError) {
	s := l.settings()
	if !derefBool(s.EnableSync) {
		return nil, l.appErr("StartSynchronizeJob", "ent.ldap.app_error", http.StatusBadRequest, errors.New("LdapSettings.EnableSync=false"))
	}

	job, appErr := l.Srv().Jobs.CreateJob(rctx, model.JobTypeLdapSync, nil)
	if appErr != nil {
		return nil, appErr
	}

	if waitForJobToFinish {
		deadline := time.Now().Add(10 * time.Minute)
		for time.Now().Before(deadline) {
			current, err := l.Srv().Store().Job().Get(rctx, job.Id)
			if err != nil {
				break
			}
			if current.Status != model.JobStatusPending && current.Status != model.JobStatusInProgress {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	return job, nil
}

// GetAllLdapUsers возвращает всех пользователей каталога (полный проход).
func (l *LDAP) GetAllLdapUsers(rctx request.CTX) ([]*model.User, *model.AppError) {
	s := l.settings()

	conn, err := newBoundConn(rctx, s)
	if err != nil {
		return nil, l.appErr("GetAllLdapUsers", "ent.ldap.app_error", http.StatusBadGateway, err)
	}
	defer conn.Close()

	filter := derefString(s.UserFilter)
	if strings.TrimSpace(filter) == "" {
		filter = "(objectClass=*)"
	}
	entries, err := searchEntries(conn, s, *s.BaseDN, filter, userAttributes(s))
	if err != nil {
		return nil, l.appErr("GetAllLdapUsers", "ent.ldap.app_error", http.StatusBadGateway, err)
	}

	users := make([]*model.User, 0, len(entries))
	for _, e := range entries {
		u, err := l.mapUser(rctx, s, e)
		if err != nil {
			// Записи без обязательных атрибутов пропускаем, sync не должен падать.
			logWarn(rctx, "ldap: пропуск записи при синхронизации", err)
			continue
		}
		users = append(users, u)
	}
	return users, nil
}

// MigrateIDAttribute переносит AuthData всех LDAP-пользователей на другой
// атрибут (mmctl ldap idmigrate), например при переходе sAMAccountName → objectSid.
func (l *LDAP) MigrateIDAttribute(rctx request.CTX, toAttribute string) error {
	s := l.settings()

	existing, err := l.Srv().Store().User().GetAllUsingAuthService(model.UserAuthServiceLdap)
	if err != nil {
		return err
	}

	for _, u := range existing {
		if u.AuthData == nil {
			continue
		}
		entry, err := l.findEntryBy(rctx, s, derefString(s.IdAttribute), *u.AuthData)
		if err != nil || entry == nil {
			logWarn(rctx, "ldap: idmigrate — запись не найдена для "+u.Username, err)
			continue
		}
		newID := entryAttr(entry, toAttribute)
		if newID == "" || newID == *u.AuthData {
			continue
		}
		if _, uErr := l.Srv().Store().User().UpdateAuthData(u.Id, model.UserAuthServiceLdap, &newID, u.Email, false); uErr != nil {
			logError(rctx, "ldap: idmigrate — не удалось обновить "+u.Id, uErr)
			return uErr
		}
	}
	return nil
}

// syncAllUsers — ядро синхронизации: создаёт недостающих, обновляет
// изменённые профили, деактивирует удалённых из каталога.
func syncAllUsers(rctx request.CTX, l *LDAP) error {
	s := l.settings()

	ldapUsers, appErr := l.GetAllLdapUsers(rctx)
	if appErr != nil {
		return appErr
	}
	byAuth := make(map[string]*model.User, len(ldapUsers))
	for _, u := range ldapUsers {
		if u.AuthData != nil {
			byAuth[*u.AuthData] = u
		}
	}

	existing, err := l.Srv().Store().User().GetAllUsingAuthService(model.UserAuthServiceLdap)
	if err != nil {
		return err
	}
	existingByAuth := make(map[string]*model.User, len(existing))
	for _, u := range existing {
		if u.AuthData != nil {
			existingByAuth[*u.AuthData] = u
		}
	}

	created, updated := 0, 0

	// Обновление существующих + деактивация пропавших.
	for _, mmUser := range existing {
		ldapUser, ok := byAuth[*mmUser.AuthData]
		if !ok {
			if mmUser.DeleteAt == 0 {
				if _, aErr := l.UpdateActive(rctx, mmUser, false); aErr != nil {
					logWarn(rctx, "ldap: sync — не удалось деактивировать "+mmUser.Username, aErr)
				}
			}
			continue
		}
		if derefBool(s.ReAddRemovedMembers) && mmUser.DeleteAt != 0 {
			if _, aErr := l.UpdateActive(rctx, mmUser, true); aErr != nil {
				logWarn(rctx, "ldap: sync — не удалось реактивировать "+mmUser.Username, aErr)
			}
		}
		if userChanged(mmUser, ldapUser) {
			mmUser.FirstName = ldapUser.FirstName
			mmUser.LastName = ldapUser.LastName
			mmUser.Nickname = ldapUser.Nickname
			mmUser.Position = ldapUser.Position
			mmUser.Email = ldapUser.Email
			if _, uErr := l.UpdateUser(rctx, mmUser, false); uErr != nil {
				logWarn(rctx, "ldap: sync — не удалось обновить "+mmUser.Username, uErr)
				continue
			}
			updated++
		}
	}

	// Создание новых (JIT по данным каталога).
	for authData, ldapUser := range byAuth {
		if _, ok := existingByAuth[authData]; ok {
			continue
		}
		if _, cErr := l.CreateUser(rctx, ldapUser); cErr != nil {
			logWarn(rctx, "ldap: sync — не удалось создать "+ldapUser.Username, cErr)
			continue
		}
		created++
	}

	rctx.Logger().LogM(mlog.MlvlInfo, "ldap: синхронизация завершена",
		mlog.Int("ldap_users", len(ldapUsers)),
		mlog.Int("created", created),
		mlog.Int("updated", updated),
	)
	return nil
}

func userChanged(mmUser, ldapUser *model.User) bool {
	return mmUser.FirstName != ldapUser.FirstName ||
		mmUser.LastName != ldapUser.LastName ||
		mmUser.Nickname != ldapUser.Nickname ||
		mmUser.Position != ldapUser.Position ||
		mmUser.Email != ldapUser.Email
}

var _ = fmt.Sprintf //nolint:unused // страховка от «а вдруг fmt не нужен» — удалить при ревью
