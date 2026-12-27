// Vikunja is a to-do list application to facilitate your life.
// Copyright 2018-present Vikunja and contributors. All rights reserved.
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package apiv2

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/modules/humabridge"
	"code.vikunja.io/api/pkg/richtext"
	"code.vikunja.io/api/pkg/web"
	"code.vikunja.io/api/pkg/web/handler"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/conditional"
)

// expandDoc lists the accepted expand values; shared between the by-id and
// by-index operations so the docs stay in sync.
const expandDoc = "Embed extra, more expensive data in each task. Repeatable. One of: subtasks, buckets, reactions, comments, comment_count, time_entries_count, is_unread. Expanding can return more tasks than the page limit (subtasks) and inflate the response."

// parseTaskExpand turns the raw `expand` query values into validated
// TaskCollectionExpandable entries. Kept package-level for the TaskCollection
// list endpoint, which accepts the same option. An invalid value returns the
// model's own validation error, which translateDomainError maps to 422.
func parseTaskExpand(raw []string) ([]models.TaskCollectionExpandable, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	expand := make([]models.TaskCollectionExpandable, 0, len(raw))
	for _, e := range raw {
		v := models.TaskCollectionExpandable(e)
		if err := v.Validate(); err != nil {
			return nil, err
		}
		expand = append(expand, v)
	}
	return expand, nil
}

// RegisterTaskRoutes wires Task CRUD onto the Huma API. The list lives on
// TaskCollection, not here.
func RegisterTaskRoutes(api huma.API) {
	tags := []string{"tasks"}

	Register(api, huma.Operation{
		OperationID: "tasks-read",
		Summary:     "Get a task",
		Description: "Returns a single task by its numeric id. Sends an ETag; pass it as If-None-Match on a later read to get a 304 Not Modified. " + expandDoc,
		Method:      "GET",
		Path:        "/tasks/{task}",
		Tags:        tags,
	}, tasksRead)

	Register(api, huma.Operation{
		OperationID: "tasks-read-by-index",
		Summary:     "Get a task by its project index",
		Description: "Returns a single task addressed by its per-project index. Historical addresses redirect. The {project} segment accepts either a numeric project id or a textual project identifier (e.g. \"PROJ\"); a value made solely of digits is always treated as an id. " + expandDoc,
		Method:      "GET",
		Path:        "/projects/{project}/tasks/by-index/{index}",
		Tags:        tags,
		Responses: map[string]*huma.Response{
			"default": defaultErrorResponse(api),
			"307": {
				Description: "Historical address; Location holds the task's current one.",
				Headers: map[string]*huma.Param{
					"Location": {
						Description: "Current v2 by-index address, query string preserved.",
						Schema:      &huma.Schema{Type: huma.TypeString, Format: "uri-reference"},
					},
					"Cache-Control": {
						Description: "no-store",
						Schema:      &huma.Schema{Type: huma.TypeString},
					},
				},
			},
		},
	}, tasksReadByIndex)

	Register(api, huma.Operation{
		OperationID: "tasks-create",
		Summary:     "Create a task",
		Description: "Creates a task in the project from the URL. The authenticated user needs write access to that project and becomes the task's creator.",
		Method:      "POST",
		Path:        "/projects/{project}/tasks",
		Tags:        tags,
	}, tasksCreate)

	Register(api, huma.Operation{
		OperationID: "tasks-update",
		Summary:     "Update a task",
		Description: "Replaces all of a task's fields; requires write access. Setting project_id to a different project moves the task and also requires write access to the target project. Use PATCH for a partial update. With description_base, the description is only replaced while it still is that text; otherwise nothing is saved and a 409 (code 4043) carries the stored description in details.description.",
		Method:      "PUT",
		Path:        "/tasks/{task}",
		Tags:        tags,
	}, tasksUpdate)

	Register(api, huma.Operation{
		OperationID: "tasks-delete",
		Summary:     "Delete a task",
		Description: "Moves a task to the trash. Requires write access to its project. Trashed tasks can be restored for 30 days before they are deleted permanently.",
		Method:      "DELETE",
		Path:        "/tasks/{task}",
		Tags:        tags,
	}, tasksDelete)
}

func init() { AddRouteRegistrar(RegisterTaskRoutes) }

type taskReadOneBody struct {
	models.Task
	MaxPermission models.Permission `json:"max_permission" readOnly:"true" doc:"The maximum permission the requesting user has on this task (0=read, 1=read/write, 2=admin)."`
}

func tasksRead(ctx context.Context, in *struct {
	ID     int64    `path:"task" doc:"The numeric id of the task."`
	Expand []string `query:"expand,explode" enum:"subtasks,buckets,reactions,comments,comment_count,time_entries_count,is_unread" doc:"Embed extra data per task. Repeatable."`
	Format string   `query:"format" enum:"html,markdown" doc:"How rich-text fields are exchanged. See the API description."`
	conditional.Params
}) (*singleReadBody[taskReadOneBody], error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	expand, err := parseTaskExpand(in.Expand)
	if err != nil {
		return nil, translateDomainError(err)
	}
	task := &models.Task{ID: in.ID, Expand: expand}
	maxPermission, err := handler.DoReadOne(ctx, task, a)
	if err != nil {
		return nil, translateDomainError(err)
	}
	body := &taskReadOneBody{Task: *task, MaxPermission: models.Permission(maxPermission)}
	convertTasksToMarkdown(ctx, &body.Task)
	return conditionalReadResponse(&in.Params, body, task.Updated, maxPermission)
}

type taskReadByIndexResponse struct {
	Status       int
	ETag         string  `header:"ETag"`
	Location     *string `header:"Location" hidden:"true"`
	CacheControl *string `header:"Cache-Control" hidden:"true"`
	Body         *taskReadOneBody
}

func tasksReadByIndex(ctx context.Context, in *struct {
	Project string   `path:"project" doc:"A numeric project id or a textual project identifier (e.g. \"PROJ\")."`
	Index   int64    `path:"index" doc:"The per-project task index."`
	Expand  []string `query:"expand,explode" enum:"subtasks,buckets,reactions,comments,comment_count,time_entries_count,is_unread" doc:"Embed extra data per task. Repeatable."`
	Format  string   `query:"format" enum:"html,markdown" doc:"How rich-text fields are exchanged. See the API description."`
	conditional.Params
}) (*taskReadByIndexResponse, error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	expand, err := parseTaskExpand(in.Expand)
	if err != nil {
		return nil, translateDomainError(err)
	}
	projectID, err := resolveProjectIdentifier(in.Project)
	if err != nil {
		return nil, err
	}

	task := &models.Task{ProjectID: projectID, Index: in.Index, Expand: expand}
	maxPermission, err := handler.DoReadOne(ctx, task, a)
	if err == nil {
		body := &taskReadOneBody{Task: *task, MaxPermission: models.Permission(maxPermission)}
		convertTasksToMarkdown(ctx, &body.Task)
		response, err := conditionalReadResponse(&in.Params, body, task.Updated, maxPermission)
		if err != nil {
			return nil, err
		}
		return &taskReadByIndexResponse{
			Status: http.StatusOK,
			ETag:   response.ETag,
			Body:   response.Body,
		}, nil
	}
	if !models.IsErrTaskDoesNotExist(err) {
		return nil, translateDomainError(err)
	}

	s := db.NewSession()
	defer s.Close()

	// Otherwise 307/403 vs 404 lets callers probe retired indexes of projects they cannot read.
	canReadProject, _, err := (&models.Project{ID: projectID}).CanRead(s, a)
	if err != nil {
		return nil, translateDomainError(err)
	}
	if !canReadProject {
		return nil, errReadForbidden(a)
	}

	taskID, err := models.GetTaskIDByIndexAlias(s, projectID, in.Index)
	if err != nil {
		return nil, translateDomainError(err)
	}

	task = &models.Task{ID: taskID}
	canRead, _, err := task.CanRead(s, a)
	if err != nil {
		return nil, translateDomainError(err)
	}
	if !canRead {
		return nil, errReadForbidden(a)
	}

	location := &url.URL{
		Path: GroupPrefix + "/projects/" + strconv.FormatInt(task.ProjectID, 10) +
			"/tasks/by-index/" + strconv.FormatInt(task.Index, 10),
	}
	if ec := humabridge.EchoContextFrom(ctx); ec != nil {
		location.RawQuery = (*ec).Request().URL.RawQuery
	}
	locationValue := location.String()
	cacheControl := "no-store"
	return &taskReadByIndexResponse{
		Status:       http.StatusTemporaryRedirect,
		Location:     &locationValue,
		CacheControl: &cacheControl,
	}, nil
}

func tasksCreate(ctx context.Context, in *struct {
	AttachTo int64               `query:"attach_to" minimum:"1" doc:"Also attach to this task in the same transaction (browser session only)."`
	Relation models.RelationKind `query:"relation" doc:"Relation from the existing task to this new task, required with attach_to."`
	Project  int64               `path:"project" doc:"The numeric id of the project to create the task in."`
	Format   string              `query:"format" enum:"html,markdown" doc:"How rich-text fields are exchanged. See the API description."`
	Body     models.Task
}) (*singleBody[models.Task], error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	task := &in.Body
	task.ProjectID = in.Project // URL wins over body
	if err := convertToHTML(ctx, &task.Description); err != nil {
		return nil, translateDomainError(err)
	}
	if err := createWithLink(ctx, task, a, in.AttachTo, func() handler.CObject {
		return &models.TaskRelation{TaskID: in.AttachTo, OtherTaskID: task.ID, RelationKind: in.Relation}
	}); err != nil {
		return nil, translateDomainError(err)
	}
	if err := addPositionsToTasks(task); err != nil {
		return nil, translateDomainError(err)
	}
	convertTasksToMarkdown(ctx, task)
	return &singleBody[models.Task]{Body: task}, nil
}

func addPositionsToTasks(tasks ...*models.Task) error {
	s := db.NewSession()
	defer s.Close()
	return models.AddPositionsToTasks(s, tasks)
}

// taskUpdateBody matches the read shape so AutoPatch's GET→PUT echo of max_permission validates.
type taskUpdateBody struct {
	models.Task
	MaxPermission   models.Permission `json:"max_permission" readOnly:"true" doc:"The maximum permission the requesting user has on this task (0=read, 1=read/write, 2=admin)."`
	DescriptionBase *string           `json:"description_base,omitempty" writeOnly:"true" doc:"Optional: the description your edit started from, exactly as you read it. If the stored description is another one by now, nothing is saved and the answer is a 409 with code 4043 and the stored one in details.description. Leave it out to replace whatever is stored."`
}

func tasksUpdate(ctx context.Context, in *struct {
	ID     int64  `path:"task"`
	Format string `query:"format" enum:"html,markdown" doc:"How rich-text fields are exchanged. See the API description."`
	Body   taskUpdateBody
}) (*singleBody[models.Task], error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	task := &in.Body.Task
	task.ID = in.ID // URL wins over body
	if err := convertToHTML(ctx, &task.Description); err != nil {
		return nil, translateDomainError(err)
	}
	if fields, isPatch := humabridge.PatchedFields(ctx); isPatch {
		task, err = patchTask(ctx, task, fields, in.Body.DescriptionBase, a)
	} else {
		err = handler.DoUpdate(ctx, fromDescription(ctx, task, in.Body.DescriptionBase, task), a)
	}
	var changed models.ErrTaskDescriptionChanged
	if errors.As(err, &changed) {
		convertToMarkdown(ctx, &changed.Description)
		return nil, translateDomainError(changed)
	}
	if err != nil {
		return nil, translateDomainError(err)
	}
	convertTasksToMarkdown(ctx, task)
	return &singleBody[models.Task]{Body: task}, nil
}

// fromDescription makes the update depend on the description its edit started from, if the request names one.
// A description that is stored already is no conflict: it is the same request sent again after a lost answer.
func fromDescription(ctx context.Context, task *models.Task, base *string, update handler.CObject) handler.CObject {
	if base == nil {
		return update
	}
	description := task.Description
	return &models.TaskUpdateFromDescription{
		TaskID:    task.ID,
		ProjectID: task.ProjectID,
		Matches: func(stored string) bool {
			if stored == *base || stored == description {
				return true
			}
			if !requestWantsMarkdown(ctx) {
				return false
			}
			markdown, err := richtext.HTMLToMarkdown(stored)
			return err == nil && markdown == *base
		},
		CRUDable:    update,
		Permissions: update,
	}
}

// patchTask saves only the fields a PATCH changed, onto the task as it is stored now.
func patchTask(ctx context.Context, task *models.Task, fields []string, descriptionBase *string, a web.Auth) (*models.Task, error) {
	fields = slices.DeleteFunc(fields, func(field string) bool { return !models.IsTaskUpdateField(field) })
	if len(fields) == 0 {
		return readWritableTask(task.ID, a)
	}
	if !slices.Contains(fields, "project_id") {
		task.ProjectID = 0
	}
	if !slices.Contains(fields, "description") {
		descriptionBase = nil
	}
	update := &models.BulkTask{
		TaskIDs: []int64{task.ID},
		Fields:  fields,
		Values:  task,
	}
	if err := handler.DoUpdate(ctx, fromDescription(ctx, task, descriptionBase, update), a); err != nil {
		if models.IsErrBulkTasksNeedAtLeastOne(err) {
			return nil, models.ErrTaskDoesNotExist{ID: task.ID}
		}
		return nil, err
	}
	return update.Tasks[0], nil
}

// readWritableTask answers a PATCH that changed nothing a task update stores, such as its labels.
func readWritableTask(id int64, a web.Auth) (*models.Task, error) {
	s := db.NewReadSession()
	defer s.Close()

	task := &models.Task{ID: id}
	canUpdate, err := task.CanUpdate(s, a)
	if err != nil {
		return nil, err
	}
	if !canUpdate {
		return nil, handler.ErrGenericForbidden{}
	}
	return task, task.ReadOne(s, a)
}

func tasksDelete(ctx context.Context, in *struct {
	ID int64 `path:"task"`
}) (*emptyBody, error) {
	a, err := authFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	if err := handler.DoDelete(ctx, &models.Task{ID: in.ID}, a); err != nil {
		return nil, translateDomainError(err)
	}
	return &emptyBody{}, nil
}

// resolveProjectIdentifier turns the {project} path segment into a numeric
// project id. A pure-digit value is always an id (mirroring v1's
// ResolveProjectIdentifier middleware); anything else is looked up as a
// case-insensitive identifier and 404s if unknown.
func resolveProjectIdentifier(raw string) (int64, error) {
	if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return id, nil
	}
	s := db.NewSession()
	defer s.Close()
	project, err := models.GetProjectSimpleByIdentifier(s, raw)
	if err != nil {
		return 0, translateDomainError(err)
	}
	return project.ID, nil
}
