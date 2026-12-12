package backups3

import (
	"bufio"
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeS3 implements the S3 operations the backup client uses, path-style:
// PUT object, list objects v2, DELETE object, get bucket location and the
// multipart upload calls (initiate, upload part, complete, abort).
type fakeS3 struct {
	t         *testing.T
	srv       *httptest.Server
	bucket    string
	accessKey string

	mu         sync.Mutex
	objects    map[string][]byte
	denyPut    bool
	denyDel    bool
	errMessage string            // <Message> of the 403 answers; the code when empty
	listExtra  []string          // keys every listing returns, whatever the prefix (a hostile server)
	deletes    []string          // keys of every DELETE object request, in order
	redirectTo string            // when set, every request is answered 307 to this base URL
	stall      chan struct{}     // when set, PUT waits until the client gives up or the test ends
	uploads    map[string]upload // multipart uploads in progress, by upload id
	nextUpload int
	parts      int      // part uploads received
	failParts  bool     // when set, every part upload is answered 500
	aborts     []string // upload ids of every abort (DELETE ?uploadId) request
	waiting    int      // stalled PUTs currently waiting
}

type upload struct {
	key   string
	parts map[int][]byte
}

func newFakeS3(t *testing.T) *fakeS3 {
	t.Helper()
	f := &fakeS3{t: t, bucket: "backups", accessKey: "test-access-key", objects: map[string][]byte{}, uploads: map[string]upload{}}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeS3) put(key string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[key] = data
}

func (f *fakeS3) get(key string) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.objects[key]
	return b, ok
}

func (f *fakeS3) keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.objects))
	for k := range f.objects {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (f *fakeS3) deny(put, del bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.denyPut, f.denyDel = put, del
}

// setErrorMessage sets the <Message> text of the 403 answers.
func (f *fakeS3) setErrorMessage(msg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errMessage = msg
}

// addListKeys makes every listing also return keys, regardless of the
// requested prefix, as a broken or hostile server might.
func (f *fakeS3) addListKeys(keys ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listExtra = append(f.listExtra, keys...)
}

// deleted returns the keys of all DELETE object requests, in order.
func (f *fakeS3) deleted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.deletes...)
}

// redirect answers every request with a 307 to base + the request URI.
func (f *fakeS3) redirect(base string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.redirectTo = base
}

// stallPuts makes PUT requests wait until the client cancels them. The
// waits end at the latest when the test ends (this cleanup runs before the
// server's Close, which waits for its handlers).
func (f *fakeS3) stallPuts() {
	f.mu.Lock()
	defer f.mu.Unlock()
	release := make(chan struct{})
	f.stall = release
	f.t.Cleanup(func() { close(release) })
}

// failPartUploads makes every multipart part upload fail with a 500.
func (f *fakeS3) failPartUploads() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failParts = true
}

// aborted returns the upload ids of all abort requests, in order.
func (f *fakeS3) aborted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.aborts...)
}

// putsWaiting returns the number of stalled PUTs currently waiting.
func (f *fakeS3) putsWaiting() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.waiting
}

// partCount returns the number of multipart part uploads received.
func (f *fakeS3) partCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.parts
}

func s3Error(w http.ResponseWriter, status int, code string) {
	s3ErrorMsg(w, status, code, code)
}

func s3ErrorMsg(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	var esc strings.Builder
	_ = xml.EscapeText(&esc, []byte(msg))
	fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>%s</Message></Error>`, code, esc.String())
}

func (f *fakeS3) denied(w http.ResponseWriter) {
	f.mu.Lock()
	msg := f.errMessage
	f.mu.Unlock()
	if msg == "" {
		msg = "AccessDenied"
	}
	s3ErrorMsg(w, http.StatusForbidden, "AccessDenied", msg)
}

// readS3Body returns the object bytes. Over plain HTTP minio-go sends the body
// "aws-chunked": <hex size>;chunk-signature=<sig>\r\n<data>\r\n ... 0;chunk-signature=<sig>\r\n\r\n
func readS3Body(r *http.Request) ([]byte, error) {
	if !strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-") {
		return io.ReadAll(r.Body)
	}
	br := bufio.NewReader(r.Body)
	var out []byte
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("chunk header: %w", err)
		}
		sizeHex, _, _ := strings.Cut(strings.TrimRight(line, "\r\n"), ";")
		n, err := strconv.ParseInt(sizeHex, 16, 64)
		if err != nil {
			return nil, fmt.Errorf("chunk size %q: %w", sizeHex, err)
		}
		if n == 0 {
			return out, nil // trailers and the final CRLF are irrelevant here
		}
		chunk := make([]byte, n)
		if _, err := io.ReadFull(br, chunk); err != nil {
			return nil, fmt.Errorf("chunk data: %w", err)
		}
		out = append(out, chunk...)
		if _, err := br.ReadString('\n'); err != nil { // CRLF after the data
			return nil, fmt.Errorf("chunk end: %w", err)
		}
	}
}

type listEntry struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	ETag         string `xml:"ETag"`
	Size         int    `xml:"Size"`
	StorageClass string `xml:"StorageClass"`
}

type listResult struct {
	XMLName     xml.Name    `xml:"http://s3.amazonaws.com/doc/2006-03-01/ ListBucketResult"`
	Name        string      `xml:"Name"`
	Prefix      string      `xml:"Prefix"`
	KeyCount    int         `xml:"KeyCount"`
	MaxKeys     int         `xml:"MaxKeys"`
	IsTruncated bool        `xml:"IsTruncated"`
	Contents    []listEntry `xml:"Contents"`
}

type initiateResult struct {
	XMLName  xml.Name `xml:"http://s3.amazonaws.com/doc/2006-03-01/ InitiateMultipartUploadResult"`
	Bucket   string   `xml:"Bucket"`
	Key      string   `xml:"Key"`
	UploadID string   `xml:"UploadId"`
}

type completeRequest struct {
	Parts []struct {
		PartNumber int    `xml:"PartNumber"`
		ETag       string `xml:"ETag"`
	} `xml:"Part"`
}

type completeResult struct {
	XMLName  xml.Name `xml:"http://s3.amazonaws.com/doc/2006-03-01/ CompleteMultipartUploadResult"`
	Location string   `xml:"Location"`
	Bucket   string   `xml:"Bucket"`
	Key      string   `xml:"Key"`
	ETag     string   `xml:"ETag"`
}

func etagOf(b []byte) string {
	sum := md5.Sum(b)
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

func writeXML(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/xml")
	io.WriteString(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(v)
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	redirectTo := f.redirectTo
	f.mu.Unlock()
	if redirectTo != "" {
		w.Header().Set("Location", redirectTo+r.URL.RequestURI())
		w.WriteHeader(http.StatusTemporaryRedirect)
		return
	}
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential="+f.accessKey+"/") {
		s3Error(w, http.StatusForbidden, "InvalidAccessKeyId")
		return
	}
	bucket, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if bucket != f.bucket {
		s3Error(w, http.StatusNotFound, "NoSuchBucket")
		return
	}
	q := r.URL.Query()
	switch {
	case r.Method == http.MethodGet && key == "" && q.Has("location"):
		w.Header().Set("Content-Type", "application/xml")
		io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/">us-east-1</LocationConstraint>`)

	case r.Method == http.MethodGet && key == "" && q.Get("list-type") == "2":
		prefix := q.Get("prefix")
		res := listResult{Name: f.bucket, Prefix: prefix, MaxKeys: 1000}
		for _, k := range f.keys() {
			if strings.HasPrefix(k, prefix) {
				b, _ := f.get(k)
				res.Contents = append(res.Contents, listEntry{
					Key: k, LastModified: "2027-03-01T12:00:00.000Z", ETag: `"etag"`, Size: len(b), StorageClass: "STANDARD",
				})
			}
		}
		f.mu.Lock()
		for _, k := range f.listExtra {
			res.Contents = append(res.Contents, listEntry{
				Key: k, LastModified: "2027-03-01T12:00:00.000Z", ETag: `"etag"`, Size: 3, StorageClass: "STANDARD",
			})
		}
		f.mu.Unlock()
		res.KeyCount = len(res.Contents)
		writeXML(w, res)

	case r.Method == http.MethodPost && key != "" && q.Has("uploads"):
		f.mu.Lock()
		if f.denyPut {
			f.mu.Unlock()
			f.denied(w)
			return
		}
		f.nextUpload++
		id := "upload-" + strconv.Itoa(f.nextUpload)
		f.uploads[id] = upload{key: key, parts: map[int][]byte{}}
		f.mu.Unlock()
		writeXML(w, initiateResult{Bucket: f.bucket, Key: key, UploadID: id})

	case r.Method == http.MethodPut && key != "" && q.Has("uploadId"):
		f.mu.Lock()
		failParts := f.failParts
		f.mu.Unlock()
		if failParts {
			// The client cancels its other parts once one fails, so their
			// bodies may end early: drain what arrives and fail the part.
			_, _ = io.Copy(io.Discard, r.Body)
			s3Error(w, http.StatusInternalServerError, "InternalError")
			return
		}
		body, err := readS3Body(r)
		if err != nil {
			f.t.Errorf("fake S3: PUT part %s: %v", key, err)
			s3Error(w, http.StatusBadRequest, "IncompleteBody")
			return
		}
		n, _ := strconv.Atoi(q.Get("partNumber"))
		f.mu.Lock()
		u, ok := f.uploads[q.Get("uploadId")]
		if ok && u.key == key && n >= 1 {
			u.parts[n] = body
			f.parts++
		}
		f.mu.Unlock()
		if !ok || u.key != key || n < 1 {
			s3Error(w, http.StatusNotFound, "NoSuchUpload")
			return
		}
		w.Header().Set("ETag", etagOf(body))
		w.WriteHeader(http.StatusOK)

	case r.Method == http.MethodPost && key != "" && q.Has("uploadId"):
		var req completeRequest
		if err := xml.NewDecoder(r.Body).Decode(&req); err != nil {
			s3Error(w, http.StatusBadRequest, "MalformedXML")
			return
		}
		f.mu.Lock()
		u, ok := f.uploads[q.Get("uploadId")]
		var data []byte
		if ok && u.key == key {
			for i, p := range req.Parts {
				b, have := u.parts[p.PartNumber]
				if !have || p.PartNumber != i+1 || p.ETag != etagOf(b) && p.ETag != strings.Trim(etagOf(b), `"`) {
					ok = false
					break
				}
				data = append(data, b...)
			}
		}
		if ok {
			f.objects[key] = data
			delete(f.uploads, q.Get("uploadId"))
		}
		f.mu.Unlock()
		if !ok {
			s3Error(w, http.StatusBadRequest, "InvalidPart")
			return
		}
		writeXML(w, completeResult{Bucket: f.bucket, Key: key, ETag: etagOf(data)})

	case r.Method == http.MethodDelete && key != "" && q.Has("uploadId"):
		f.mu.Lock()
		f.aborts = append(f.aborts, q.Get("uploadId"))
		delete(f.uploads, q.Get("uploadId"))
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)

	case r.Method == http.MethodPut && key != "":
		f.mu.Lock()
		stall := f.stall
		f.mu.Unlock()
		if stall != nil {
			// Consume the body first: net/http notices a closed connection,
			// and cancels the request context, only once the body is read.
			_, _ = io.Copy(io.Discard, r.Body)
			f.mu.Lock()
			f.waiting++
			f.mu.Unlock()
			defer func() {
				f.mu.Lock()
				f.waiting--
				f.mu.Unlock()
			}()
			select {
			case <-r.Context().Done(): // the client gave up; nothing is stored
			case <-stall:
			}
			return
		}
		body, err := readS3Body(r)
		if err != nil {
			f.t.Errorf("fake S3: PUT %s: %v", key, err)
			s3Error(w, http.StatusBadRequest, "IncompleteBody")
			return
		}
		f.mu.Lock()
		denied := f.denyPut
		if !denied {
			f.objects[key] = body
		}
		f.mu.Unlock()
		if denied {
			f.denied(w)
			return
		}
		w.Header().Set("ETag", etagOf(body))
		w.WriteHeader(http.StatusOK)

	case r.Method == http.MethodDelete && key != "":
		f.mu.Lock()
		f.deletes = append(f.deletes, key)
		denied := f.denyDel
		if !denied {
			delete(f.objects, key)
		}
		f.mu.Unlock()
		if denied {
			f.denied(w)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		f.t.Errorf("fake S3: unexpected request %s %s", r.Method, r.URL)
		s3Error(w, http.StatusMethodNotAllowed, "MethodNotAllowed")
	}
}

// newFakeClient returns a fake S3 and a real client pointed at it.
func newFakeClient(t *testing.T, prefix string, keep int) (*fakeS3, *Client) {
	t.Helper()
	f := newFakeS3(t)
	cl, err := New(Config{
		Endpoint:  f.srv.URL, // http://127.0.0.1:port
		Region:    "us-east-1",
		Bucket:    f.bucket,
		Prefix:    prefix,
		AccessKey: f.accessKey,
		SecretKey: "test-secret-key",
		Keep:      keep,
	}, nil)
	if err != nil {
		t.Fatalf("backups3.New: %v", err)
	}
	return f, cl
}
