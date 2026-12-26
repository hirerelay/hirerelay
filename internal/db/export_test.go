// SPDX-License-Identifier: AGPL-3.0-only

package db

import "time"

func SetConnectionWait(database *Database, wait time.Duration) {
	database.connectionWait = wait
}
