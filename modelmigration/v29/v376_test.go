// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"testing"

	"gitea.dev/modelmigration/migrationtest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type projectBoardBeforeSortMode struct {
	ID        int64 `xorm:"pk autoincr"`
	ProjectID int64
}

func (projectBoardBeforeSortMode) TableName() string {
	return "project_board"
}

type projectBoardWithSortMode struct {
	ID       int64 `xorm:"pk autoincr"`
	SortMode int8  `xorm:"NOT NULL DEFAULT 0"`
}

func (projectBoardWithSortMode) TableName() string {
	return "project_board"
}

func TestAddSortModeToProjectBoard(t *testing.T) {
	x, deferable := migrationtest.PrepareTestEnv(t, 0, new(projectBoardBeforeSortMode))
	defer deferable()
	if x == nil || t.Failed() {
		return
	}

	_, err := x.Insert(&projectBoardBeforeSortMode{ProjectID: 1})
	require.NoError(t, err)
	require.NoError(t, AddSortModeToProjectBoard(t.Context(), x))

	var column projectBoardWithSortMode
	has, err := x.ID(1).Get(&column)
	require.NoError(t, err)
	assert.True(t, has)
	assert.EqualValues(t, 0, column.SortMode)
}
