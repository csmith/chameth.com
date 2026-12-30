package syndications

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"chameth.com/chameth.com/features/media"
	"chameth.com/chameth.com/features/notes"
	"chameth.com/x/atproto"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"
	sdktemporal "go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const (
	noteWorkflowName        = "chameth.com.SyndicateNote"
	noteBlueskyActivityName = "chameth.com.syndicationNoteBluesky"
)

// SyndicateNote starts posting a note to Bluesky. The Bluesky post's record
// key is derived from the note, so starting it again never duplicates the
// post. Without a notes account configured it does nothing, leaving the note
// for SyndicateAllNotes to pick up once one is.
func SyndicateNote(ctx context.Context, tc client.Client, id int, path string, createdAt time.Time) error {
	if !notesAccountConfigured() {
		slog.Warn("Not syndicating note: no notes account configured", "path", path)
		return nil
	}

	args := syndicateNoteArgs{
		Path:      path,
		RecordKey: recordKey(createdAt, id),
	}
	_, err := tc.ExecuteWorkflow(ctx,
		client.StartWorkflowOptions{
			ID:                       "syndicate-note:" + args.Path + ":" + args.RecordKey,
			TaskQueue:                taskQueue,
			WorkflowIDConflictPolicy: enumspb.WORKFLOW_ID_CONFLICT_POLICY_USE_EXISTING,
		},
		noteWorkflowName,
		args,
	)
	if err != nil {
		return fmt.Errorf("failed to start syndication for note %s: %w", path, err)
	}
	return nil
}

// SyndicateAllNotes starts syndication for every note without a Bluesky post
// recorded, picking up any whose earlier attempts gave up.
func SyndicateAllNotes(ctx context.Context, tc client.Client) error {
	unsyndicated, err := getUnsyndicatedNotes(ctx)
	if err != nil {
		return fmt.Errorf("failed to get notes needing syndication: %w", err)
	}

	var errs []error
	for _, note := range unsyndicated {
		errs = append(errs, SyndicateNote(ctx, tc, note.ID, note.Path, note.Date))
	}
	return errors.Join(errs...)
}

type syndicateNoteArgs struct {
	Path      string
	RecordKey string
}

func syndicateNoteWorkflow(ctx workflow.Context, args syndicateNoteArgs) error {
	ctx = workflow.WithActivityOptions(ctx,
		workflow.ActivityOptions{
			StartToCloseTimeout: 2 * time.Minute,
			RetryPolicy: &sdktemporal.RetryPolicy{
				InitialInterval:    30 * time.Second,
				BackoffCoefficient: 2,
				MaximumInterval:    30 * time.Minute,
				MaximumAttempts:    10,
			},
		},
	)

	var blueskyURL string
	err := workflow.ExecuteActivity(ctx, noteBlueskyActivityName, args.Path, args.RecordKey).Get(ctx, &blueskyURL)
	if err != nil || blueskyURL == "" {
		return err
	}
	return workflow.ExecuteActivity(ctx,
		storeActivityName,
		newSyndication{
			Path:        args.Path,
			ExternalURL: blueskyURL,
			Name:        "Bluesky",
			Disposition: "anchor",
		},
	).Get(ctx, nil)
}

// noteBlueskyActivity uploads the note's images and puts its text as a Bluesky post with the given
// key, and returns its public URL. It returns an empty URL if the note already
// has one recorded. Putting the same key again replaces the post rather than
// adding another.
func noteBlueskyActivity(ctx context.Context, path, recordKey string) (string, error) {
	existing, err := getSyndicationsByPathAndName(ctx, path, "Bluesky")
	if err != nil {
		return "", err
	}
	if len(existing) > 0 {
		return "", nil
	}

	note, err := notes.GetNoteByPath(ctx, path)
	if err != nil {
		return "", fmt.Errorf("failed to get note: %w", err)
	}

	if !notesAccountConfigured() {
		return "", sdktemporal.NewNonRetryableApplicationError("no notes account configured", "NotConfigured", nil)
	}
	client, err := login(ctx, *notesHandle, *notesPassword)
	if err != nil {
		return "", pdsError(err, "failed to log in to PDS")
	}

	var embed any
	if len(note.Images) > 0 {
		images, err := uploadNoteImages(ctx, client, note.Images)
		if err != nil {
			return "", err
		}
		embed = newBlueskyImagesEmbed(images)
	}

	post := newBlueskyPost(note.Text, []string{"en"}, note.CreatedAt.UTC(), embed)
	for _, link := range notes.Links(note.Text) {
		post.Facets = append(post.Facets, newBlueskyLinkFacet(link.Start, link.End, link.URL))
	}

	if _, err := client.PutRecord(ctx, blueskyPostCollection, recordKey, post); err != nil {
		return "", pdsError(err, "failed to put Bluesky post")
	}

	publicURL := blueskyPostURL(*notesHandle, recordKey)
	slog.Info("Syndicated note to Bluesky", "path", note.Path, "url", publicURL)
	return publicURL, nil
}

func uploadNoteImages(ctx context.Context, client *atproto.Client, images []notes.Image) ([]blueskyImage, error) {
	uploaded := make([]blueskyImage, len(images))
	for i, img := range images {
		m, err := media.GetMediaByID(ctx, img.MediaID)
		if err != nil {
			return nil, fmt.Errorf("failed to get image %d: %w", img.MediaID, err)
		}
		blob, err := client.UploadBlob(ctx, m.ContentType, m.Data)
		if err != nil {
			return nil, pdsError(err, fmt.Sprintf("failed to upload image %d to PDS", img.MediaID))
		}
		uploaded[i] = newBlueskyImage(blob, img.Alt, img.Width, img.Height)
	}
	return uploaded, nil
}

func notesAccountConfigured() bool {
	return *notesHandle != "" && *notesPassword != ""
}
