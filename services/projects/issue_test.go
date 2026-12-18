// Copyright 2025 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package project

import (
	"strconv"
	"testing"

	"gitea.dev/models/db"
	issues_model "gitea.dev/models/issues"
	org_model "gitea.dev/models/organization"
	project_model "gitea.dev/models/project"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/timeutil"

	"github.com/stretchr/testify/assert"
)

func TestSortProjectIssues(t *testing.T) {
	issueList := func() issues_model.IssueList {
		return issues_model.IssueList{
			{ID: 1, Index: 3, CreatedUnix: timeutil.TimeStamp(100), UpdatedUnix: timeutil.TimeStamp(500)},
			{ID: 2, Index: 1, CreatedUnix: timeutil.TimeStamp(200), UpdatedUnix: timeutil.TimeStamp(300), ClosedUnix: timeutil.TimeStamp(1000), IsClosed: true},
			{ID: 3, Index: 2, CreatedUnix: timeutil.TimeStamp(300), UpdatedUnix: timeutil.TimeStamp(400), ClosedUnix: timeutil.TimeStamp(2000), IsClosed: true},
			{ID: 4, Index: 4, CreatedUnix: timeutil.TimeStamp(100), UpdatedUnix: timeutil.TimeStamp(600), ClosedUnix: timeutil.TimeStamp(3000)},
		}
	}

	for _, testCase := range []struct {
		name     string
		sortMode project_model.ColumnSortMode
		expected []int64
	}{
		{"manual", project_model.ColumnSortModeManual, []int64{1, 2, 3, 4}},
		{"newest first", project_model.ColumnSortModeNewestFirst, []int64{3, 2, 4, 1}},
		{"oldest first", project_model.ColumnSortModeOldestFirst, []int64{1, 4, 2, 3}},
		{"recently updated", project_model.ColumnSortModeRecentlyUpdated, []int64{4, 1, 3, 2}},
		{"recently closed with open fallback", project_model.ColumnSortModeRecentlyClosed, []int64{3, 2, 4, 1}},
		{"issue number ascending", project_model.ColumnSortModeIssueNumberAscending, []int64{2, 3, 1, 4}},
		{"issue number descending", project_model.ColumnSortModeIssueNumberDescending, []int64{4, 1, 3, 2}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			issues := issueList()
			sortProjectIssues(issues, testCase.sortMode)
			ids := make([]int64, len(issues))
			for i, issue := range issues {
				ids[i] = issue.ID
			}
			assert.Equal(t, testCase.expected, ids)
		})
	}
}

func TestSortProjectIssuesManualRoundTrip(t *testing.T) {
	assert.NoError(t, unittest.PrepareTestDatabase())

	project := unittest.AssertExistsAndLoadBean(t, &project_model.Project{ID: 1})
	column, err := project_model.GetColumn(t.Context(), 1)
	assert.NoError(t, err)
	_, err = db.Exec(t.Context(), "UPDATE `project_issue` SET project_board_id=1, sorting=CASE issue_id WHEN 1 THEN 2 WHEN 2 THEN 0 WHEN 3 THEN 1 END WHERE project_id=? AND issue_id IN (1, 2, 3)", project.ID)
	assert.NoError(t, err)

	loadIDs := func() []int64 {
		t.Helper()
		result, err := LoadIssuesFromProject(t.Context(), project, &issues_model.IssuesOptions{RepoIDs: []int64{1}})
		assert.NoError(t, err)
		ids := make([]int64, len(result[column.ID]))
		for i, issue := range result[column.ID] {
			ids[i] = issue.ID
		}
		return ids
	}

	assert.Equal(t, []int64{2, 3, 1}, loadIDs())
	column.SortMode = project_model.ColumnSortModeNewestFirst
	assert.NoError(t, project_model.UpdateColumn(t.Context(), column))
	assert.Equal(t, []int64{3, 2, 1}, loadIDs())

	column.SortMode = project_model.ColumnSortModeManual
	assert.NoError(t, project_model.UpdateColumn(t.Context(), column))
	assert.Equal(t, []int64{2, 3, 1}, loadIDs())
}

func Test_Projects(t *testing.T) {
	assert.NoError(t, unittest.PrepareTestDatabase())

	userAdmin := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 1})
	user2 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	org3 := unittest.AssertExistsAndLoadBean(t, &org_model.Organization{ID: 3})
	user4 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 4})
	// user15 is on org3's team7 (write access to the public repo32 only), so it can see org3 public repos
	// but has no access to the private repo3 — a genuine "no permission to the private repo" org member.
	user15 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 15})

	t.Run("User projects", func(t *testing.T) {
		for _, issueID := range []int64{1, 4} {
			projectIssue := project_model.ProjectIssue{
				ProjectID:       4,
				IssueID:         issueID,
				ProjectColumnID: 4,
			}
			err := db.Insert(t.Context(), &projectIssue)
			assert.NoError(t, err)
			defer func() {
				_, err := db.DeleteByID[project_model.ProjectIssue](t.Context(), projectIssue.ID)
				assert.NoError(t, err)
			}()
		}

		projects, err := db.Find[project_model.Project](t.Context(), project_model.SearchOptions{
			OwnerID: user2.ID,
		})
		assert.NoError(t, err)
		assert.Len(t, projects, 3)
		assert.EqualValues(t, 4, projects[0].ID)

		for _, testCase := range []struct {
			name       string
			options    issues_model.IssuesOptions
			issueCount int
		}{
			{"Authenticated user", issues_model.IssuesOptions{Owner: user2, Doer: user2}, 2},                                        // user2 can visit both issues, one from public repository one from private repository
			{"Anonymous user", issues_model.IssuesOptions{AllPublic: true}, 1},                                                      // anonymous user can only visit public repo issues
			{"Authenticated user with no permission to the private repo", issues_model.IssuesOptions{Owner: user2, Doer: user4}, 1}, // user4 can only visit public repo issues
		} {
			t.Run(testCase.name, func(t *testing.T) {
				columnIssues, err := LoadIssuesFromProject(t.Context(), projects[0], &testCase.options)
				assert.NoError(t, err)
				assert.Len(t, columnIssues, 1) // 4 has 2 issues, 6 will not contains here because 0 issues
				assert.Len(t, columnIssues[4], testCase.issueCount)
			})
		}
	})

	t.Run("Org projects", func(t *testing.T) {
		project1 := project_model.Project{
			Title:        "project in an org",
			OwnerID:      org3.ID,
			Type:         project_model.TypeOrganization,
			TemplateType: project_model.TemplateTypeBasicKanban,
		}
		err := project_model.NewProject(t.Context(), &project1)
		assert.NoError(t, err)
		defer func() {
			err := project_model.DeleteProjectByID(t.Context(), project1.ID)
			assert.NoError(t, err)
		}()

		// Get the default column created by the template (issues will be assigned here)
		defaultColumn, err := project1.MustDefaultColumn(t.Context())
		assert.NoError(t, err)

		// issue 6 belongs to private repo 3 under org 3
		issue6 := unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{ID: 6})
		_, _, err = issues_model.IssueAssignOrRemoveProject(t.Context(), issue6, user2, []int64{project1.ID})
		assert.NoError(t, err)

		// issue 16 belongs to public repo 16 under org 3
		issue16 := unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{ID: 16})
		_, _, err = issues_model.IssueAssignOrRemoveProject(t.Context(), issue16, user2, []int64{project1.ID})
		assert.NoError(t, err)

		projects, err := db.Find[project_model.Project](t.Context(), project_model.SearchOptions{
			OwnerID: org3.ID,
		})
		assert.NoError(t, err)
		assert.Len(t, projects, 1)
		assert.Equal(t, project1.ID, projects[0].ID)

		for _, testCase := range []struct {
			name       string
			options    issues_model.IssuesOptions
			issueCount int
		}{
			{"Authenticated user", issues_model.IssuesOptions{Owner: org3.AsUser(), Doer: userAdmin}, 2}, // admin can visit both issues, one from public repository one from private repository
			{"Anonymous user", issues_model.IssuesOptions{AllPublic: true}, 1},                           // anonymous user can only visit public repo issues
			// user2 is on org3's Owners team and has owner access to the private repo3, so it is not a
			// valid "no permission" subject; user15 has no access to repo3 but can see the public repo32.
			{"Authenticated user with no permission to the private repo", issues_model.IssuesOptions{Owner: org3.AsUser(), Doer: user15}, 1}, // user15 can only visit public repo issues
			// user2 is on org3's Owners team, so it has access to the private repo3 and must see both the
			// public and the private issue — the owner-team access that team.authorize grants at runtime.
			{"Org owner team member", issues_model.IssuesOptions{Owner: org3.AsUser(), Doer: user2}, 2}, // owner-team member visits both public and private issues
		} {
			t.Run(testCase.name, func(t *testing.T) {
				columnIssues, err := LoadIssuesFromProject(t.Context(), projects[0], &testCase.options)
				assert.NoError(t, err)
				assert.Len(t, columnIssues, 1) // default column has 2 issues
				assert.Len(t, columnIssues[defaultColumn.ID], testCase.issueCount)
			})
		}
	})

	t.Run("Moving an issue in one project keeps its column in other projects", func(t *testing.T) {
		repo1 := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})
		// issue 11 is in repo1 but in no fixture project, so reconciling its memberships disturbs nothing
		issue11 := unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{ID: 11})

		projects := make([]*project_model.Project, 2)
		for i := range projects {
			projects[i] = &project_model.Project{
				Title:        "multi-project isolation " + strconv.Itoa(i),
				RepoID:       repo1.ID,
				Type:         project_model.TypeRepository,
				TemplateType: project_model.TemplateTypeBasicKanban,
			}
			assert.NoError(t, project_model.NewProject(t.Context(), projects[i]))
			defer func() {
				assert.NoError(t, project_model.DeleteProjectByID(t.Context(), projects[i].ID))
			}()
		}

		_, _, err := issues_model.IssueAssignOrRemoveProject(t.Context(), issue11, user2, []int64{projects[0].ID, projects[1].ID})
		assert.NoError(t, err)

		// the column the issue must stay in for the second project
		otherColumn, err := projects[1].MustDefaultColumn(t.Context())
		assert.NoError(t, err)

		// move the issue into a non-default column of the first project only
		targetColumn := &project_model.Column{Title: "target", ProjectID: projects[0].ID}
		assert.NoError(t, project_model.NewColumn(t.Context(), targetColumn))
		assert.NoError(t, MoveIssueAfter(t.Context(), user2, targetColumn, issue11, 0))

		unittest.AssertExistsAndLoadBean(t, &project_model.ProjectIssue{
			IssueID: issue11.ID, ProjectID: projects[0].ID, ProjectColumnID: targetColumn.ID,
		})
		unittest.AssertExistsAndLoadBean(t, &project_model.ProjectIssue{
			IssueID: issue11.ID, ProjectID: projects[1].ID, ProjectColumnID: otherColumn.ID,
		})
	})

	t.Run("Moving an issue never moves other cards", func(t *testing.T) {
		project := &project_model.Project{Title: "incremental move", RepoID: 1, Type: project_model.TypeRepository}
		assert.NoError(t, project_model.NewProject(t.Context(), project))
		defer func() {
			assert.NoError(t, project_model.DeleteProjectByID(t.Context(), project.ID))
		}()
		colA := &project_model.Column{Title: "A", ProjectID: project.ID}
		colB := &project_model.Column{Title: "B", ProjectID: project.ID}
		assert.NoError(t, project_model.NewColumn(t.Context(), colA))
		assert.NoError(t, project_model.NewColumn(t.Context(), colB))
		for i, id := range []int64{1, 2, 3, 5} {
			assert.NoError(t, db.Insert(t.Context(), &project_model.ProjectIssue{IssueID: id, ProjectID: project.ID, ProjectColumnID: colA.ID, Sorting: int64(i)}))
		}
		issue := func(id int64) *issues_model.Issue {
			return unittest.AssertExistsAndLoadBean(t, &issues_model.Issue{ID: id})
		}
		order := func(col *project_model.Column) (ids []int64) {
			rows, err := project_model.GetColumnIssueSortings(t.Context(), col, 0)
			assert.NoError(t, err)
			for i, row := range rows {
				assert.EqualValues(t, i, row.Sorting)
				ids = append(ids, row.IssueID)
			}
			return ids
		}

		assert.NoError(t, MoveIssueAfter(t.Context(), user2, colB, issue(1), 0))
		assert.NoError(t, MoveIssueAfter(t.Context(), user2, colA, issue(2), 1))
		assert.Equal(t, []int64{3, 5, 2}, order(colA))
		assert.NoError(t, MoveIssueAfter(t.Context(), user2, colA, issue(5), 0))
		assert.Equal(t, []int64{5, 3, 2}, order(colA))
		assert.NoError(t, MoveIssueAfter(t.Context(), user2, colA, issue(5), 3))
		assert.Equal(t, []int64{3, 5, 2}, order(colA))
		assert.Equal(t, []int64{1}, order(colB))
		assert.NoError(t, project_model.SetIssueSorting(t.Context(), colA, 1, 99))
		assert.Equal(t, []int64{1}, order(colB))
	})

	t.Run("Repository projects", func(t *testing.T) {
		repo1 := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 1})

		projects, err := db.Find[project_model.Project](t.Context(), project_model.SearchOptions{
			RepoID: repo1.ID,
		})
		assert.NoError(t, err)
		assert.Len(t, projects, 1)
		assert.EqualValues(t, 1, projects[0].ID)

		for _, testCase := range []struct {
			name    string
			options issues_model.IssuesOptions
		}{
			{"Authenticated user", issues_model.IssuesOptions{RepoIDs: []int64{repo1.ID}, Doer: userAdmin}},
			{"Anonymous user", issues_model.IssuesOptions{AllPublic: true}},
			{"Authenticated user with no permission to the private repo", issues_model.IssuesOptions{RepoIDs: []int64{repo1.ID}, Doer: user2}},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				columnIssues, err := LoadIssuesFromProject(t.Context(), projects[0], &testCase.options)
				assert.NoError(t, err)
				assert.Len(t, columnIssues, 3)
				assert.Len(t, columnIssues[1], 2)
				assert.Len(t, columnIssues[2], 1)
				assert.Len(t, columnIssues[3], 1)
			})
		}
	})
}
