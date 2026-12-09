package db

import (
	"database/sql"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
)

func nullTimeToPtr(nt sql.NullTime) *time.Time {
	if !nt.Valid {
		return nil
	}
	return &nt.Time
}

// nullStringFromOptional bridges Go's "" sentinel for absent string
// fields to sqlc's sql.NullString. Empty string → invalid (NULL),
// any other value → valid.
func nullStringFromOptional(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func userFromSqliteGetRow(r sqlc.GetUserByIDRow) authmodel.User {
	return authmodel.User{
		ID:                     r.ID,
		Username:               r.Username,
		DisplayName:            r.DisplayName,
		PasswordHash:           r.PasswordHash,
		AvatarPath:             r.AvatarPath,
		Role:                   r.Role,
		IsActive:               r.IsActive,
		MaxSessions:            int(r.MaxSessions),
		CreatedAt:              r.CreatedAt,
		LastLoginAt:            nullTimeToPtr(r.LastLoginAt),
		ParentUserID:           r.ParentUserID.String,
		PINHash:                r.PinHash.String,
		MaxContentRating:       r.MaxContentRating.String,
		PasswordChangeRequired: r.PasswordChangeRequired,
		AccessExpiresAt:        nullTimeToPtr(r.AccessExpiresAt),
		AvatarColor:            r.AvatarColor.String,
		CanUpload:              r.CanUpload,
		UploadQuotaBytes:       r.UploadQuotaBytes,
		UploadUsedBytes:        r.UploadUsedBytes,
		IsOwner:                r.IsOwner,
		CanManageAdmins:        r.CanManageAdmins,
		CanManageUsers:         r.CanManageUsers,
		CanManageLibraries:     r.CanManageLibraries,
		CanManageIPTV:          r.CanManageIptv,
		CanEditMetadata:        r.CanEditMetadata,
		CanChangeArtwork:       r.CanChangeArtwork,
		CanViewAudit:           r.CanViewAudit,
	}
}

func userFromSqliteGetByUsernameRow(r sqlc.GetUserByUsernameRow) authmodel.User {
	return authmodel.User{
		ID:                     r.ID,
		Username:               r.Username,
		DisplayName:            r.DisplayName,
		PasswordHash:           r.PasswordHash,
		AvatarPath:             r.AvatarPath,
		Role:                   r.Role,
		IsActive:               r.IsActive,
		MaxSessions:            int(r.MaxSessions),
		CreatedAt:              r.CreatedAt,
		LastLoginAt:            nullTimeToPtr(r.LastLoginAt),
		ParentUserID:           r.ParentUserID.String,
		PINHash:                r.PinHash.String,
		MaxContentRating:       r.MaxContentRating.String,
		PasswordChangeRequired: r.PasswordChangeRequired,
		AccessExpiresAt:        nullTimeToPtr(r.AccessExpiresAt),
		AvatarColor:            r.AvatarColor.String,
		CanUpload:              r.CanUpload,
		UploadQuotaBytes:       r.UploadQuotaBytes,
		UploadUsedBytes:        r.UploadUsedBytes,
		IsOwner:                r.IsOwner,
		CanManageAdmins:        r.CanManageAdmins,
		CanManageUsers:         r.CanManageUsers,
		CanManageLibraries:     r.CanManageLibraries,
		CanManageIPTV:          r.CanManageIptv,
		CanEditMetadata:        r.CanEditMetadata,
		CanChangeArtwork:       r.CanChangeArtwork,
		CanViewAudit:           r.CanViewAudit,
	}
}

func userFromSqliteListRow(r sqlc.ListUsersRow) authmodel.User {
	return authmodel.User{
		ID:                     r.ID,
		Username:               r.Username,
		DisplayName:            r.DisplayName,
		AvatarPath:             r.AvatarPath,
		Role:                   r.Role,
		IsActive:               r.IsActive,
		CreatedAt:              r.CreatedAt,
		LastLoginAt:            nullTimeToPtr(r.LastLoginAt),
		ParentUserID:           r.ParentUserID.String,
		PINHash:                r.PinHash.String,
		MaxContentRating:       r.MaxContentRating.String,
		PasswordChangeRequired: r.PasswordChangeRequired,
		AccessExpiresAt:        nullTimeToPtr(r.AccessExpiresAt),
		AvatarColor:            r.AvatarColor.String,
		CanUpload:              r.CanUpload,
		UploadQuotaBytes:       r.UploadQuotaBytes,
		UploadUsedBytes:        r.UploadUsedBytes,
		IsOwner:                r.IsOwner,
		CanManageAdmins:        r.CanManageAdmins,
		CanManageUsers:         r.CanManageUsers,
		CanManageLibraries:     r.CanManageLibraries,
		CanManageIPTV:          r.CanManageIptv,
		CanEditMetadata:        r.CanEditMetadata,
		CanChangeArtwork:       r.CanChangeArtwork,
		CanViewAudit:           r.CanViewAudit,
	}
}

func userFromPgGetRow(r sqlc_pg.GetUserByIDRow) authmodel.User {
	return authmodel.User{
		ID:                     r.ID,
		Username:               r.Username,
		DisplayName:            r.DisplayName,
		PasswordHash:           r.PasswordHash,
		AvatarPath:             r.AvatarPath,
		Role:                   r.Role,
		IsActive:               r.IsActive,
		MaxSessions:            int(r.MaxSessions),
		CreatedAt:              r.CreatedAt,
		LastLoginAt:            nullTimeToPtr(r.LastLoginAt),
		ParentUserID:           r.ParentUserID.String,
		PINHash:                r.PinHash.String,
		MaxContentRating:       r.MaxContentRating.String,
		PasswordChangeRequired: r.PasswordChangeRequired,
		AccessExpiresAt:        nullTimeToPtr(r.AccessExpiresAt),
		AvatarColor:            r.AvatarColor.String,
		CanUpload:              r.CanUpload,
		UploadQuotaBytes:       r.UploadQuotaBytes,
		UploadUsedBytes:        r.UploadUsedBytes,
		IsOwner:                r.IsOwner,
		CanManageAdmins:        r.CanManageAdmins,
		CanManageUsers:         r.CanManageUsers,
		CanManageLibraries:     r.CanManageLibraries,
		CanManageIPTV:          r.CanManageIptv,
		CanEditMetadata:        r.CanEditMetadata,
		CanChangeArtwork:       r.CanChangeArtwork,
		CanViewAudit:           r.CanViewAudit,
	}
}

func userFromPgGetByUsernameRow(r sqlc_pg.GetUserByUsernameRow) authmodel.User {
	return authmodel.User{
		ID:                     r.ID,
		Username:               r.Username,
		DisplayName:            r.DisplayName,
		PasswordHash:           r.PasswordHash,
		AvatarPath:             r.AvatarPath,
		Role:                   r.Role,
		IsActive:               r.IsActive,
		MaxSessions:            int(r.MaxSessions),
		CreatedAt:              r.CreatedAt,
		LastLoginAt:            nullTimeToPtr(r.LastLoginAt),
		ParentUserID:           r.ParentUserID.String,
		PINHash:                r.PinHash.String,
		MaxContentRating:       r.MaxContentRating.String,
		PasswordChangeRequired: r.PasswordChangeRequired,
		AccessExpiresAt:        nullTimeToPtr(r.AccessExpiresAt),
		AvatarColor:            r.AvatarColor.String,
		CanUpload:              r.CanUpload,
		UploadQuotaBytes:       r.UploadQuotaBytes,
		UploadUsedBytes:        r.UploadUsedBytes,
		IsOwner:                r.IsOwner,
		CanManageAdmins:        r.CanManageAdmins,
		CanManageUsers:         r.CanManageUsers,
		CanManageLibraries:     r.CanManageLibraries,
		CanManageIPTV:          r.CanManageIptv,
		CanEditMetadata:        r.CanEditMetadata,
		CanChangeArtwork:       r.CanChangeArtwork,
		CanViewAudit:           r.CanViewAudit,
	}
}

func userFromPgListRow(r sqlc_pg.ListUsersRow) authmodel.User {
	return authmodel.User{
		ID:                     r.ID,
		Username:               r.Username,
		DisplayName:            r.DisplayName,
		AvatarPath:             r.AvatarPath,
		Role:                   r.Role,
		IsActive:               r.IsActive,
		CreatedAt:              r.CreatedAt,
		LastLoginAt:            nullTimeToPtr(r.LastLoginAt),
		ParentUserID:           r.ParentUserID.String,
		PINHash:                r.PinHash.String,
		MaxContentRating:       r.MaxContentRating.String,
		PasswordChangeRequired: r.PasswordChangeRequired,
		AccessExpiresAt:        nullTimeToPtr(r.AccessExpiresAt),
		AvatarColor:            r.AvatarColor.String,
		CanUpload:              r.CanUpload,
		UploadQuotaBytes:       r.UploadQuotaBytes,
		UploadUsedBytes:        r.UploadUsedBytes,
		IsOwner:                r.IsOwner,
		CanManageAdmins:        r.CanManageAdmins,
		CanManageUsers:         r.CanManageUsers,
		CanManageLibraries:     r.CanManageLibraries,
		CanManageIPTV:          r.CanManageIptv,
		CanEditMetadata:        r.CanEditMetadata,
		CanChangeArtwork:       r.CanChangeArtwork,
		CanViewAudit:           r.CanViewAudit,
	}
}
