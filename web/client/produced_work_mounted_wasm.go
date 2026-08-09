//go:build js && wasm

package main

import (
	"context"
	"time"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/web/frontend/primitives"
	"codeflux.dev/codeflux/web/frontend/producedwork"
	"codeflux.dev/codeflux/web/frontend/sessionclient"
	"github.com/monstercameron/GoGRPCBridge/pkg/grpctunnel"
	"github.com/monstercameron/GoWebComponents/v5/fetch"
	"github.com/monstercameron/GoWebComponents/v5/ui"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const mountedProducedWorkTimeout = 8 * time.Second

// producedWorkPageLimit is what one listing asks for.
//
// The store refuses an out-of-range limit rather than clamping it, so this
// stays inside the declared 1-100 bound. A run that wrote more than this
// reports HasMore rather than silently showing a prefix.
const producedWorkPageLimit = 50

// useMountedProducedWork reads the files one task's runs wrote (FE-007).
//
// It goes through ReviewService.ListTaskArtifacts and GetTaskArtifact rather
// than through /code, and that choice is recorded in FE-006: /code reads the
// canonical path off disk at git HEAD, and a rung's program lives on a task
// branch that was never accepted, so its repository renders empty. SQLite is
// the authoritative store; the artifacts are the durable record of what a run
// produced, and this reads them.
func useMountedProducedWork(
	taskID domain.TaskID,
	mode primitives.Mode,
) ui.Node {
	selected := ui.UseState("")

	listing := fetch.UseResource(func(parent context.Context) (producedWorkListing, error) {
		if taskID.IsZero() {
			return producedWorkListing{}, nil
		}
		ctx, cancel := context.WithTimeout(parent, mountedProducedWorkTimeout)
		defer cancel()
		connection, err := grpctunnel.DialContext(
			ctx, sessionclient.BridgePath,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		)
		if err != nil {
			return producedWorkListing{}, err
		}
		defer func() { _ = connection.Close() }()
		response, err := codefluxv1.NewReviewServiceClient(connection).ListTaskArtifacts(
			ctx, &codefluxv1.ListTaskArtifactsRequest{
				TaskId: &codefluxv1.StableIdentity{
					Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_TASK,
					Value: taskID.String(),
				},
				Page: &codefluxv1.PageRequest{Limit: producedWorkPageLimit},
			})
		if err != nil {
			return producedWorkListing{}, err
		}
		return producedWorkListing{
			Files:   producedWorkFiles(response),
			HasMore: response.GetPage().GetHasMore(),
		}, nil
	}, taskID.String())

	listed := listing.Get()
	// The selection follows the listing rather than being remembered across
	// tasks: an artifact identity from the previous task would be refused, and
	// the refusal is indistinguishable from a missing file to a reader.
	selection := selected.Get()
	if listed.Ready && listed.Error == nil {
		if !producedWorkHasArtifact(listed.Value.Files, selection) {
			selection = ""
		}
	}

	content := fetch.UseResource(func(parent context.Context) (*producedwork.Content, error) {
		if taskID.IsZero() || selection == "" {
			return nil, nil
		}
		artifactID, err := domain.ParseArtifactID(selection)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(parent, mountedProducedWorkTimeout)
		defer cancel()
		connection, dialErr := grpctunnel.DialContext(
			ctx, sessionclient.BridgePath,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		)
		if dialErr != nil {
			return nil, dialErr
		}
		defer func() { _ = connection.Close() }()
		response, readErr := codefluxv1.NewReviewServiceClient(connection).GetTaskArtifact(
			ctx, &codefluxv1.GetTaskArtifactRequest{
				TaskId: &codefluxv1.StableIdentity{
					Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_TASK,
					Value: taskID.String(),
				},
				ArtifactId: &codefluxv1.StableIdentity{
					Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_ARTIFACT,
					Value: artifactID.String(),
				},
			})
		if readErr != nil {
			return nil, readErr
		}
		return producedWorkContent(response, artifactID.String()), nil
	}, taskID.String()+"|"+selection)

	props := producedwork.Props{
		Mode: mode, SelectedArtifactID: selection,
		OnSelect: selected.Set, OnRetry: listing.Reload,
	}
	switch {
	case taskID.IsZero():
		props.State = producedwork.StateUnavailable
	case listed.Error != nil:
		props.State, props.Error = producedwork.StateFailed, listed.Error.Error()
	case listed.Loading || !listed.Ready:
		props.State = producedwork.StateLoading
	default:
		props.State = producedwork.StateReady
		props.Files, props.HasMore = listed.Value.Files, listed.Value.HasMore
		// Stated on every non-empty listing, because the limitation is real and
		// not detectable from here: for artifacts recorded before migration
		// 000041, content this task produced that an earlier task recorded
		// first was never attributed to it and cannot be recovered.
		props.Incomplete = len(listed.Value.Files) > 0
	}
	read := content.Get()
	switch {
	case selection == "":
		props.ContentState = producedwork.StateUnavailable
	case read.Error != nil:
		props.ContentState, props.ContentError = producedwork.StateFailed, read.Error.Error()
	case read.Loading || !read.Ready:
		props.ContentState = producedwork.StateLoading
	default:
		props.ContentState, props.Content = producedwork.StateReady, read.Value
	}
	return producedwork.Panel(props)
}

// producedWorkListing is one coordinator answer about what a task wrote.
type producedWorkListing struct {
	Files   []producedwork.File
	HasMore bool
}
