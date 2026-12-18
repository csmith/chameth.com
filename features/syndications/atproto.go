package syndications

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"time"

	"chameth.com/chameth.com/content/markdown"
	"chameth.com/chameth.com/features/media"
	"chameth.com/chameth.com/features/posts"
	"chameth.com/chameth.com/templates"
	"chameth.com/x/atproto"
	xtemporal "chameth.com/x/temporal"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	sdktemporal "go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

var (
	pdsUrl   = flag.String("atproto-pds-url", "", "Base URL for the ATProto PDS to store records on")
	handle   = flag.String("atproto-handle", "", "Handle for the account on the ATProto PDS")
	password = flag.String("atproto-password", "", "App-specific password for the account on the ATProto PDS")

	notesHandle   = flag.String("notes-atproto-handle", "", "Handle for the notes account on the ATProto PDS")
	notesPassword = flag.String(
		"notes-atproto-password",
		"",
		"App-specific password for the notes account on the ATProto PDS",
	)
)

const (
	standardSitePublicationUri  = "at://did:plc:hwpfviglvxef74s5w4fhywt7/site.standard.publication/3mnmr7tmggs2e"
	standardSitePublicationRkey = "3mnmr7tmggs2e"
	authorDid                   = "did:plc:dqehxkfb3kv6bx7tfkvyzdt4"

	documentRel = "site.standard.document"

	taskQueue    = "chameth.com.syndications"
	workflowName = "chameth.com.SyndicatePost"

	documentActivityName = "chameth.com.syndicationDocument"
	blueskyActivityName  = "chameth.com.syndicationBluesky"
	storeActivityName    = "chameth.com.syndicationStore"
)

func RegisterGoroutine(ctx context.Context, tc client.Client) func() {
	return func() {
		xtemporal.KeepWorkerRunning(ctx,
			func() xtemporal.Worker {
				w := worker.New(tc, taskQueue, worker.Options{})
				w.RegisterWorkflowWithOptions(syndicatePostWorkflow, workflow.RegisterOptions{Name: workflowName})
				w.RegisterActivityWithOptions(documentActivity, activity.RegisterOptions{Name: documentActivityName})
				w.RegisterActivityWithOptions(blueskyActivity, activity.RegisterOptions{Name: blueskyActivityName})
				w.RegisterActivityWithOptions(storeActivity, activity.RegisterOptions{Name: storeActivityName})
				w.RegisterWorkflowWithOptions(syndicateNoteWorkflow, workflow.RegisterOptions{Name: noteWorkflowName})
				w.RegisterActivityWithOptions(
					noteBlueskyActivity,
					activity.RegisterOptions{Name: noteBlueskyActivityName},
				)
				return w
			},
			xtemporal.WithWorkerLogger(slog.With("task_queue", taskQueue)),
			xtemporal.WithOnStart(func() {
				if err := SyndicateAllPosts(ctx, tc); err != nil {
					slog.Error("Failed to start post syndication", "error", err)
				}
				if err := SyndicateAllNotes(ctx, tc); err != nil {
					slog.Error("Failed to start note syndication", "error", err)
				}
			}),
		)
	}
}

// SyndicateAllPosts starts a syndication workflow for each published post
// missing a standard.site document or Bluesky post. Record keys and workflow
// IDs are derived from the post, so a post that is already being syndicated
// isn't started again, and a run that follows a failed one replaces the
// records the failed run created instead of adding more.
func SyndicateAllPosts(ctx context.Context, tc client.Client) error {
	unsyndicated, err := getUnsyndicatedAtProtoPosts(ctx)
	if err != nil {
		return fmt.Errorf("failed to get posts needing AT Proto syndication: %w", err)
	}

	var errs []error
	for _, post := range unsyndicated {
		args := syndicatePostArgs{
			Path:      post.Path,
			RecordKey: recordKey(post.Date, post.ID),
		}
		_, err := tc.ExecuteWorkflow(ctx,
			client.StartWorkflowOptions{
				ID:                       "syndicate-post:" + args.Path + ":" + args.RecordKey,
				TaskQueue:                taskQueue,
				WorkflowIDConflictPolicy: enumspb.WORKFLOW_ID_CONFLICT_POLICY_USE_EXISTING,
			},
			workflowName,
			args,
		)
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to start syndication for %s: %w", post.Path, err))
		}
	}
	return errors.Join(errs...)
}

// recordKey gives the key shared by a post's document and Bluesky post.
func recordKey(date time.Time, id int) string {
	// The post's ID as the clock ID keeps posts with the same date apart.
	return atproto.TID(date, uint(id))
}

type syndicatePostArgs struct {
	Path      string
	RecordKey string
}

func syndicatePostWorkflow(ctx workflow.Context, args syndicatePostArgs) error {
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

	path := args.Path
	var document documentResult
	if err := workflow.ExecuteActivity(ctx, documentActivityName, path, args.RecordKey).Get(ctx,
		&document,
	); err != nil {
		return err
	}
	if document.Created {
		err := workflow.ExecuteActivity(ctx,
			storeActivityName,
			newSyndication{
				Path:        path,
				ExternalURL: document.Ref.URI,
				Name:        "standard.site document",
				Disposition: "link",
				Rel:         new(documentRel),
			},
		).Get(ctx, nil)
		if err != nil {
			return err
		}
	}

	var blueskyURL string
	err := workflow.ExecuteActivity(ctx, blueskyActivityName, path, args.RecordKey, document.Ref).Get(ctx, &blueskyURL)
	if err != nil || blueskyURL == "" {
		return err
	}
	return workflow.ExecuteActivity(ctx,
		storeActivityName,
		newSyndication{
			Path:        path,
			ExternalURL: blueskyURL,
			Name:        "Bluesky",
			Disposition: "anchor",
		},
	).Get(ctx, nil)
}

type documentResult struct {
	Ref     atproto.Ref
	Created bool
}

// documentActivity returns the post's standard.site document, putting one
// with the given key if the post doesn't already have one recorded.
func documentActivity(ctx context.Context, path, recordKey string) (documentResult, error) {
	client, err := newClient(ctx)
	if err != nil {
		return documentResult{}, pdsError(err, "failed to log in to PDS")
	}

	existing, err := getSyndicationsByPathAndRel(ctx, path, documentRel)
	if err != nil {
		return documentResult{}, err
	}
	if len(existing) > 0 {
		uri := existing[0].ExternalURL
		ref, err := client.GetRecord(ctx, standardSiteDocumentCollection, uri[strings.LastIndex(uri, "/")+1:], nil)
		if errors.Is(err, atproto.ErrRecordNotFound) {
			return documentResult{}, pdsError(err, "recorded standard.site document "+uri+" no longer exists")
		}
		return documentResult{Ref: ref}, pdsError(err, "failed to get standard.site document")
	}

	post, description, blob, err := postDetails(ctx, client, path)
	if err != nil {
		return documentResult{}, err
	}

	ref, err := client.PutRecord(ctx,
		standardSiteDocumentCollection,
		recordKey,
		newStandardSiteDocument(
			standardSitePublicationUri,
			post.Path,
			post.Title,
			description,
			blob,
			post.Date,
			authorDid,
		),
	)
	if err != nil {
		return documentResult{}, pdsError(err, "failed to put standard.site.document")
	}

	slog.Info("Automatically created standard.site.document", "path", post.Path, "uri", ref.URI)
	return documentResult{Ref: ref, Created: true}, nil
}

// blueskyActivity puts a Bluesky post for the post with the given key, and
// returns its public URL. It returns an empty URL if the post already has one
// recorded.
func blueskyActivity(ctx context.Context, path, recordKey string, docRef atproto.Ref) (string, error) {
	existing, err := getSyndicationsByPathAndName(ctx, path, "Bluesky")
	if err != nil {
		return "", err
	}
	if len(existing) > 0 {
		return "", nil
	}

	client, err := newClient(ctx)
	if err != nil {
		return "", pdsError(err, "failed to log in to PDS")
	}

	publicationRef, err := client.GetRecord(ctx, standardSitePublicationCollection, standardSitePublicationRkey, nil)
	if err != nil {
		return "", pdsError(err, "failed to get standard.site publication ref")
	}

	post, description, blob, err := postDetails(ctx, client, path)
	if err != nil {
		return "", err
	}

	_, err = client.PutRecord(ctx,
		blueskyPostCollection,
		recordKey,
		newBlueskyPost(
			"",
			[]string{"en"},
			post.Date,
			newBlueskyExternalEmbed(
				templates.SiteURL()+post.Path,
				post.Title,
				description,
				blob,
				[]atproto.Ref{publicationRef, docRef},
			),
		),
	)
	if err != nil {
		return "", pdsError(err, "failed to put Bluesky post")
	}

	publicURL := blueskyPostURL(*handle, recordKey)

	slog.Info("Automatically created Bluesky syndication", "path", post.Path, "url", publicURL)
	return publicURL, nil
}

type newSyndication struct {
	Path        string
	ExternalURL string
	Name        string
	Disposition string
	Rel         *string
}

// storeActivity records a syndication created by an earlier activity. A row
// for the same URL left by a previous attempt is kept rather than duplicated.
func storeActivity(ctx context.Context, s newSyndication) error {
	return createSyndicationIfMissing(ctx, s.Path, s.ExternalURL, s.Name, s.Disposition, s.Rel)
}

// postDetails loads the post with its description and uploaded OpenGraph
// image. A failed image upload is logged and leaves the blob nil.
func postDetails(ctx context.Context, client *atproto.Client, path string) (*posts.Post, string, *atproto.Blob, error) {
	post, err := posts.GetPostByPath(ctx, path)
	if err != nil {
		return nil, "", nil, fmt.Errorf("failed to get post: %w", err)
	}
	description := html.UnescapeString(markdown.FirstParagraph(post.Content))

	openGraph, err := media.GetOpenGraphDetailsForEntity(ctx, "post", post.ID)
	if err != nil {
		return nil, "", nil, err
	}

	var blob *atproto.Blob
	if openGraph != nil {
		uploaded, err := client.UploadBlob(ctx, openGraph.ContentType, openGraph.Data)
		if err != nil {
			slog.Warn("Failed to upload blob to PDS", "error", err)
		} else {
			blob = &uploaded
		}
	}
	return post, description, blob, nil
}

func newClient(ctx context.Context) (*atproto.Client, error) {
	return login(ctx, *handle, *password)
}

func login(ctx context.Context, handle, password string) (*atproto.Client, error) {
	if *pdsUrl == "" {
		return nil, errors.New("atproto PDS server not configured")
	}

	return atproto.Login(ctx, *pdsUrl, handle, password)
}

// pdsError wraps an error from the PDS, marking it non-retryable if the PDS
// won't give a different answer next time.
func pdsError(err error, message string) error {
	if err == nil {
		return nil
	}
	wrapped := fmt.Errorf("%s: %w", message, err)
	var pdsErr *atproto.Error
	if errors.As(err, &pdsErr) && !atproto.Retryable(err) {
		return sdktemporal.NewNonRetryableApplicationError(wrapped.Error(), "PDSError", wrapped)
	}
	return wrapped
}
