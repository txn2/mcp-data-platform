package awsanswer_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/upstreamauth/awsanswer"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/awssig"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/awssig/awssigtest"
)

const (
	keyID  = "AKIDEXAMPLE"
	secret = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"
)

// TestReadTellsTheSettingsApart signs with one wrong setting at a time,
// and reads which one the service names, in both of the forms AWS answers in.
func TestReadTellsTheSettingsApart(t *testing.T) {
	right := func() (awssig.Key, awssig.Scope, time.Time) {
		return awssig.Key{ID: keyID, Secret: secret}, awssig.Scope{Region: "eu-central-1", Service: "sqs"}, time.Now()
	}
	cases := map[string]struct {
		change func(*awssig.Key, *awssig.Scope, *time.Time)
		cause  string
	}{
		"right":            {func(*awssig.Key, *awssig.Scope, *time.Time) {}, ""},
		"the secret key":   {func(k *awssig.Key, _ *awssig.Scope, _ *time.Time) { k.Secret = "another" }, "aws_secret_access_key does not match"},
		"the key ID":       {func(k *awssig.Key, _ *awssig.Scope, _ *time.Time) { k.ID = "AKIDOTHER" }, "does not know aws_access_key_id"},
		"the region":       {func(_ *awssig.Key, s *awssig.Scope, _ *time.Time) { s.Region = "us-east-1" }, "aws_region is not"},
		"the service":      {func(_ *awssig.Key, s *awssig.Scope, _ *time.Time) { s.Service = "sns" }, "aws_service is not"},
		"a clock too slow": {func(_ *awssig.Key, _ *awssig.Scope, at *time.Time) { *at = at.Add(-10 * time.Minute) }, "the clock of the platform"},
		"a clock too fast": {func(_ *awssig.Key, _ *awssig.Scope, at *time.Time) { *at = at.Add(10 * time.Minute) }, "the clock of the platform"},
	}
	for _, xml := range []bool{false, true} {
		srv := httptest.NewServer(&awssigtest.Service{Region: "eu-central-1", Name: "sqs", KeyID: keyID, Secret: secret, XML: xml})
		t.Cleanup(srv.Close)
		for name, c := range cases {
			key, scope, at := right()
			c.change(&key, &scope, &at)
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/", http.NoBody)
			require.NoError(t, err)
			_, err = awssig.Sign(req, key, scope, at)
			require.NoError(t, err)
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			said, cause := awsanswer.Read(resp.StatusCode, resp.Header, resp.Body)
			_ = resp.Body.Close()
			if c.cause == "" {
				assert.Empty(t, said+cause, name)
				continue
			}
			assert.Contains(t, cause, c.cause, name)
			assert.NotContains(t, said, secret)
		}
	}
}

// TestReadOfWhatServicesAnswer reads answers as AWS documents them.
func TestReadOfWhatServicesAnswer(t *testing.T) {
	cases := []struct {
		name, body, kind string
		said, cause      string
	}{
		{
			name:  "API Gateway, which writes out what it expected",
			body:  "{\"message\":\"The request signature we calculated does not match the signature you provided. Check your AWS Secret Access Key and signing method. Consult the service documentation for details.\\n\\nThe Canonical String for this request should have been\\n'GET\\n/v1/people/jane.doe@example.com'\\n\\nThe String-to-Sign should have been\\n'AWS4-HMAC-SHA256'\"}",
			said:  "The request signature we calculated does not match the signature you provided. Check your AWS Secret Access Key and signing method. Consult the service documentation for details.",
			cause: "aws_secret_access_key does not match",
		},
		{
			name: "a REST service, with the code in a header", kind: "InvalidSignatureException:http://internal.amazon.com/coral/com.amazon.coral.service/",
			body: `{"message":"Signature expired: 20250830T123600Z is now earlier than 20250830T124500Z (20250830T125000Z - 5 min.)"}`,
			said: "InvalidSignatureException: Signature expired: 20250830T123600Z is now earlier than", cause: "the clock of the platform",
		},
		{
			name: "a file store with the wrong region",
			body: `<?xml version="1.0" encoding="UTF-8"?><Error><Code>AuthorizationHeaderMalformed</Code><Message>The authorization header is malformed; the region 'us-east-1' is wrong; expecting 'eu-central-1'</Message><Region>eu-central-1</Region></Error>`,
			said: "expecting 'eu-central-1'", cause: "aws_region is not",
		},
		{
			name: "a file store with an unknown key",
			body: `<Error><Code>InvalidAccessKeyId</Code><Message>The AWS Access Key Id you provided does not exist in our records.</Message><AWSAccessKeyId>AKIDEXAMPLE</AWSAccessKeyId></Error>`,
			said: "InvalidAccessKeyId: The AWS Access Key Id you provided", cause: "does not know aws_access_key_id",
		},
		{
			name: "AppSync",
			body: `{"errors":[{"errorType":"UnrecognizedClientException","message":"The security token included in the request is invalid."}]}`,
			said: "UnrecognizedClientException: The security token", cause: "does not know aws_access_key_id",
		},
		{
			name: "a key without a right, which was signed well",
			body: `{"Message":"User: arn:aws:iam::123456789012:user/platform is not authorized to perform: execute-api:Invoke"}`,
			said: "is not authorized to perform",
		},
		{name: "a page that is not AWS's", body: "<html><body>Bad gateway"},
		{name: "nothing"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			header := http.Header{}
			if c.kind != "" {
				header.Set("X-Amzn-Errortype", c.kind)
			}
			said, cause := awsanswer.Read(http.StatusForbidden, header, strings.NewReader(c.body))
			assert.Contains(t, said, c.said)
			assert.NotContains(t, said, "jane.doe")
			if c.cause == "" {
				assert.Empty(t, cause)
				return
			}
			assert.Contains(t, cause, c.cause)
		})
	}
	long, _ := awsanswer.Read(http.StatusBadRequest, nil, strings.NewReader(`{"message":"`+strings.Repeat("ä", 5000)+`"}`))
	assert.LessOrEqual(t, len([]rune(long)), 401)
	said, cause := awsanswer.Read(http.StatusOK, nil, strings.NewReader(`{"message":"InvalidSignatureException"}`))
	assert.Empty(t, said+cause)
}

// TestReadAtTheEdges: an answer that only names what is wrong, one that is a
// redirect, and one as long as what is shown.
func TestReadAtTheEdges(t *testing.T) {
	read := func(status int, body string) (said, cause string) {
		return awsanswer.Read(status, http.Header{}, strings.NewReader(body))
	}
	said, cause := read(http.StatusForbidden, `{"code":"InvalidSignatureException"}`)
	assert.Equal(t, "InvalidSignatureException", said)
	assert.Contains(t, cause, "aws_secret_access_key does not match")

	_, cause = read(http.StatusMultipleChoices, `<Error><Code>PermanentRedirect</Code></Error>`)
	assert.Contains(t, cause, "aws_region is not")

	whole := strings.Repeat("a", 400)
	said, _ = read(http.StatusForbidden, `{"message":"`+whole+`"}`)
	assert.Equal(t, whole, said)
	said, _ = read(http.StatusForbidden, `{"message":"`+whole+`a"}`)
	assert.Equal(t, whole+"…", said)
}
