// Copyright 2026 The Kubeflow Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package mlmd

import (
	"context"
	"fmt"

	"gorm.io/gorm"
)

// MariaDB before 10.6.1 can leave a multi-table rename partially applied.
// Record intent on the existing migration checkpoint and rename one table
// at a time. The original table remains available throughout recovery.
func (dialect migrationDialect) swapTasks(ctx context.Context, db *gorm.DB) error {
	db = db.WithContext(ctx)
	if dialect != mariaDBLegacyMigration {
		return db.Exec("RENAME TABLE tasks TO tasks_pre_migration, tasks_migration_tmp TO tasks").Error
	}
	if err := db.Exec("ALTER TABLE mlmd_migration_state ADD COLUMN IF NOT EXISTS TaskSwapPrepared tinyint NOT NULL DEFAULT 0").Error; err != nil {
		return err
	}
	if err := db.Exec("UPDATE mlmd_migration_state SET TaskSwapPrepared=1 WHERE ID=1").Error; err != nil {
		return err
	}
	var prepared bool
	if err := db.Raw("SELECT TaskSwapPrepared=1 FROM mlmd_migration_state WHERE ID=1").Row().Scan(&prepared); err != nil {
		return err
	}
	if !prepared {
		return fmt.Errorf("MariaDB task swap checkpoint could not be verified")
	}
	if err := db.Exec("RENAME TABLE tasks TO tasks_pre_migration").Error; err != nil {
		return err
	}
	return db.Exec("RENAME TABLE tasks_migration_tmp TO tasks").Error
}

func taskSwapPrepared(ctx context.Context, db schemaReader) (bool, error) {
	var column int
	err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='mlmd_migration_state' AND COLUMN_NAME='TaskSwapPrepared'").Scan(&column)
	if err != nil || column != 1 {
		return false, err
	}
	var prepared bool
	err = db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM mlmd_migration_state WHERE ID=1 AND TaskSwapPrepared=1 AND CacheCutoffInSec>0)").Scan(&prepared)
	return prepared, err
}

// Restore the legacy name only. The usual migration will revalidate and
// resynchronize the staged copy from the original source before promoting it.
func (dialect migrationDialect) restoreInterruptedTaskSwap(ctx context.Context, db *gorm.DB) error {
	if err := dialect.qualifyTaskSchema(ctx, db, "tasks_pre_migration", true, false); err != nil {
		return err
	}
	if err := dialect.qualifyTaskSchema(ctx, db, "tasks_migration_tmp", false, false); err != nil {
		return err
	}
	if err := dialect.qualifyRunForeignKeyCollations(ctx, db, "tasks_migration_tmp"); err != nil {
		return err
	}
	if err := dialect.rejectInboundLegacyForeignKeys(ctx, db, "tasks_pre_migration"); err != nil {
		return err
	}
	if err := dialect.checkTaskSwapMetadataLocks(ctx, db); err != nil {
		return err
	}
	return db.WithContext(ctx).Exec("RENAME TABLE tasks_pre_migration TO tasks").Error
}
