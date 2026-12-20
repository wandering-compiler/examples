package business

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	appbiz "github.com/wandering-compiler/examples/single-binary/w17/stubs/business/app"
	"github.com/wandering-compiler/examples/single-binary/w17/stubs/egress"
	payerspb "github.com/wandering-compiler/examples/single-binary/w17/stubs/pb/clients/payers"
	quotespb "github.com/wandering-compiler/examples/single-binary/w17/stubs/pb/clients/quotes"
	statementspb "github.com/wandering-compiler/examples/single-binary/w17/stubs/pb/clients/statements"
	examplepb "github.com/wandering-compiler/examples/single-binary/w17/stubs/pb/domains/app/example"
	"github.com/wandering-compiler/sdk/go/lib/kvfs"
	"github.com/wandering-compiler/sdk/go/lib/storage"
	distxpb "github.com/wandering-compiler/sdk/go/pb/common/distx"
	"github.com/wandering-compiler/sdk/go/service/tx/distx"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// NotesFacadeServer is the hand-written NotesFacade implementation. Its
// downstreams are the storage clients — reached by direct in-process call
// when this facade runs inside the single app-server — plus two file
// stores: the read-only one for `app-uploads`, which is how it reaches the
// bytes of a file the gateway wrote, and the writable one for
// `app-exports`, where it puts the files it makes.
type NotesFacadeServer struct {
	examplepb.UnimplementedNotesFacadeServer
	noteMut   examplepb.NoteMutationClient
	noteQuery examplepb.NoteQueryClient
	uploads   *storage.ObjectReader
	exports   *storage.ObjectWriter
	distTx    distxpb.W17DistributedTransactionClient

	// self is THIS service as the bundle serves it — wrapped by its emit
	// wrapper — set from what registry.RegisterNotesFacadeServer returned.
	// Composition goes through it so the callee's (w17.event_emit) fires; a
	// call on s itself would skip the wrapper.
	self examplepb.NotesFacadeServer
}

// NewNotesFacadeServer builds the facade from the injected storage
// clients + file stores + transaction client.
func NewNotesFacadeServer(noteMut examplepb.NoteMutationClient, noteQuery examplepb.NoteQueryClient, uploads *storage.ObjectReader, exports *storage.ObjectWriter, distTx distxpb.W17DistributedTransactionClient) *NotesFacadeServer {
	return &NotesFacadeServer{noteMut: noteMut, noteQuery: noteQuery, uploads: uploads, exports: exports, distTx: distTx}
}

// ExportNote renders the note as a text file, PUTS it on the business
// tier's own store and records the handle.
//
// PutPlaced derives the key from NoteExportFilePlacement — NoteExport.file's
// own (w17.field).upload, generated into the contract — so nothing here
// names a path or a sub-bucket rule, exactly as ReadAttachment names none:
// change the field's upload config and this handler follows.
func (s *NotesFacadeServer) ExportNote(ctx context.Context, req *examplepb.ExportNoteReq) (*examplepb.NoteExport, error) {
	note, err := s.noteQuery.GetNote(ctx, &examplepb.GetNoteReq{NoteId: req.GetNoteId()})
	if err != nil {
		return nil, err
	}
	handle, err := s.exports.PutPlaced(ctx, appbiz.NoteExportFilePlacement, bytes.NewReader(noteText(note)))
	if err != nil {
		return nil, fmt.Errorf("put export: %w", err)
	}
	row, err := s.noteMut.RecordNoteExport(ctx, &examplepb.RecordNoteExportReq{NoteId: note.GetId(), File: handle})
	if err != nil {
		// No row names the object, so nothing ever reads or deletes it:
		// remove what this call stored, as the gateway rolls back an upload
		// whose request failed. The handle is this call's own (kvfs.Put
		// keys every write uniquely), so no other row loses its file.
		_ = s.exports.Delete(context.WithoutCancel(ctx), handle)
		return nil, err
	}
	return row, nil
}

// Quote asks the third-party Quotes API for a quote, through the egress
// client generated from its OpenAPI document (proto/clients/quotes). The
// call is an ordinary gRPC call: the bundle serves the client in-process,
// so the HTTP request, the credential, the retry and the error mapping are
// not this handler's — an unknown quote comes back NOT_FOUND, as the API's
// 404 maps, and passes through as it is.
func (s *NotesFacadeServer) Quote(ctx context.Context, req *examplepb.QuoteReq) (*examplepb.QuoteResp, error) {
	q, err := egress.Quotes().GetQuote(ctx, &quotespb.GetQuoteRequest{Id: req.GetId()})
	if err != nil {
		return nil, err
	}
	return &examplepb.QuoteResp{Id: q.GetId(), Text: q.GetText(), Author: q.GetAuthor()}, nil
}

// LastStatement asks a third-party API for a customer's last statement with
// the customer's own token, which that API takes only as a URL path segment
// (proto/clients/statements, generated with --per-call-credential-in-path
// token). The request message has no field for the token: the call brings it
// as egress.APIKey, the runtime escapes it into `{token}`, and spans and
// errors carry the template, never the token.
//
// The client codes an upstream 401 INTERNAL, because for a client with a
// credential of its own it means that credential is wrong. Here the
// credential is the caller's: a 401 means the token they gave is refused,
// so it is answered as their bad input.
func (s *NotesFacadeServer) LastStatement(ctx context.Context, req *examplepb.StatementReq) (*examplepb.StatementResp, error) {
	st, err := egress.Statements(egress.APIKey(req.GetToken())).Last(ctx, &statementspb.LastRequest{})
	if upstreamReason(err) == "UPSTREAM_HTTP_401" {
		return nil, status.Error(codes.InvalidArgument, "the statements API refused the token")
	}
	if err != nil {
		return nil, err
	}
	return &examplepb.StatementResp{Id: st.GetId(), Balance: st.GetBalance()}, nil
}

// upstreamReason is the reason an egress error carries in its ErrorInfo
// (UPSTREAM_HTTP_<status> for an upstream's answer), or "".
func upstreamReason(err error) string {
	st, ok := status.FromError(err)
	if !ok || err == nil {
		return ""
	}
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok {
			return info.GetReason()
		}
	}
	return ""
}

// PayerStatus asks a third-party SOAP register whether a VAT payer is
// reliable, through the egress client generated from its WSDL
// (proto/clients/payers). The envelope, the SOAPAction, the retry and the
// fault mapping are the client's: a Client fault comes back
// INVALID_ARGUMENT and passes through as it is.
func (s *NotesFacadeServer) PayerStatus(ctx context.Context, req *examplepb.PayerStatusReq) (*examplepb.PayerStatusResp, error) {
	res, err := egress.Payers().GetStatus(ctx, &payerspb.StatusRequest{Dic: []string{req.GetDic()}})
	if err != nil {
		return nil, err
	}
	if len(res.GetPayer()) == 0 {
		return nil, status.Errorf(codes.NotFound, "no payer %s", req.GetDic())
	}
	p := res.GetPayer()[0]
	out := &examplepb.PayerStatusResp{
		Dic:       p.GetDic(),
		Reliable:  p.GetUnreliable() == payerspb.Reliability_RELIABILITY_NE,
		Deposit:   p.GetDeposit().GetValue() + " " + p.GetDeposit().GetCurrency(),
		CheckedAt: p.GetCheckedAt().AsTime().Format("2006-01-02T15:04:05Z07:00"),
	}
	if accts := p.GetAccount(); len(accts) > 0 {
		switch a := accts[0].GetChoice().(type) {
		case *payerspb.Account_Domestic:
			out.Account = a.Domestic.GetNumber() + "/" + a.Domestic.GetBank()
		case *payerspb.Account_Iban:
			out.Account = a.Iban
		}
	}
	return out, nil
}

// NoteText answers the same rendering per request, as the HTTP body
// (`raw_response`): nothing is stored.
func (s *NotesFacadeServer) NoteText(ctx context.Context, req *examplepb.NoteTextReq) (*examplepb.NoteTextResp, error) {
	note, err := s.noteQuery.GetNote(ctx, &examplepb.GetNoteReq{NoteId: req.GetNoteId()})
	if err != nil {
		return nil, err
	}
	return &examplepb.NoteTextResp{
		Body:     noteText(note),
		Mime:     "text/plain; charset=utf-8",
		FileName: fmt.Sprintf("note-%d.txt", note.GetId()),
	}, nil
}

// noteText is the file both methods make: the title, a blank line, the body.
func noteText(n *examplepb.Note) []byte {
	return []byte(n.GetTitle() + "\n\n" + n.GetBody() + "\n")
}

// CreateNoteCheckedComposed reuses CreateNoteChecked THROUGH s.self — the
// served, emit-wrapped server — so its NoteChecked is published exactly as
// when the gateway calls it.
func (s *NotesFacadeServer) CreateNoteCheckedComposed(ctx context.Context, req *examplepb.CreateNoteCheckedReq) (*examplepb.Note, error) {
	return s.self.CreateNoteChecked(ctx, req)
}

// CreateNoteCheckedInTx composes CreateNoteChecked inside this method's own
// transaction. Its NoteChecked is parked until the transaction commits; a
// "rollback:" title fails the method AFTER the composed call returned, and
// then neither the note nor its event exists.
func (s *NotesFacadeServer) CreateNoteCheckedInTx(ctx context.Context, req *examplepb.CreateNoteCheckedReq) (*examplepb.Note, error) {
	var note *examplepb.Note
	err := distx.Run(ctx, s.distTx, &distxpb.BeginRequest{ConnectionName: "app-postgres"}, func(ctx context.Context) error {
		var err error
		if note, err = s.self.CreateNoteChecked(ctx, req); err != nil {
			return err
		}
		if strings.HasPrefix(req.GetTitle(), "rollback:") {
			return status.Error(codes.Aborted, "rolled back on purpose, after the composed call succeeded")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return note, nil
}

// ReadAttachment resolves the note's attachment row, then reads the
// stored object through the injected store.
//
// The two steps are the whole point: `stored_path` is a storage HANDLE,
// not a filesystem path, and it is passed to Open verbatim. Nothing here
// knows the store's root (that is the binary's, from W17_STORE_APP_UPLOADS_DSN)
// or the field's path / sub-bucket rule (that is the gateway's, at write
// time) — which is why this handler survives a change to either.
func (s *NotesFacadeServer) ReadAttachment(ctx context.Context, req *examplepb.ReadAttachmentReq) (*examplepb.ReadAttachmentResp, error) {
	row, err := s.noteQuery.GetNoteAttachment(ctx, &examplepb.GetNoteAttachmentReq{NoteId: req.GetNoteId()})
	if err != nil {
		return nil, err
	}
	body, err := s.uploads.Open(ctx, row.GetStoredPath())
	if err != nil {
		// A handle in the column with no object behind it is the shape a
		// mismatched bucket root produces, so it gets its own status
		// rather than a generic Internal: NotFound here means "the row
		// says there is a file and the store disagrees".
		if errors.Is(err, kvfs.ErrNotFound) {
			return nil, status.Errorf(codes.NotFound, "attachment %q is not in the store", row.GetStoredPath())
		}
		return nil, fmt.Errorf("open attachment: %w", err)
	}
	defer func() { _ = body.Close() }()

	counting := &countingReader{inner: body}
	firstLine := ""
	scanner := bufio.NewScanner(counting)
	if scanner.Scan() {
		firstLine = scanner.Text()
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read attachment: %w", err)
	}
	// Drain the rest so byte_count is the object's size and not just the
	// part the scanner happened to buffer.
	if _, err := io.Copy(io.Discard, counting); err != nil {
		return nil, fmt.Errorf("read attachment: %w", err)
	}
	return &examplepb.ReadAttachmentResp{ByteCount: counting.n, FirstLine: firstLine}, nil
}

// countingReader tallies the bytes actually read from the store.
type countingReader struct {
	inner io.Reader
	n     int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.inner.Read(p)
	c.n += int64(n)
	return n, err
}

// CreateNoteChecked applies a trivial business rule (tags the title) then
// delegates to the storage tier's CreateNote. The downstream call rides
// the injected client — an in-process inprocgrpc.Conn in the app-server,
// so this hop is a direct function dispatch, not a network round-trip.
func (s *NotesFacadeServer) CreateNoteChecked(ctx context.Context, req *examplepb.CreateNoteCheckedReq) (*examplepb.Note, error) {
	return s.noteMut.CreateNote(ctx, &examplepb.CreateNoteReq{
		OwnerId: req.GetOwnerId(),
		Title:   "[checked] " + req.GetTitle(),
		Body:    req.GetBody(),
	})
}
