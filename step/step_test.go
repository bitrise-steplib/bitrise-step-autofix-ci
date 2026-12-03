package step

import (
	"testing"

	"github.com/bitrise-io/go-utils/v2/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_isPRBuild(t *testing.T) {
	tests := []struct {
		name     string
		prNumber string
		want     bool
	}{
		{name: "not a PR build", prNumber: "", want: false},
		{name: "PR build", prNumber: "123", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Step{envRepo: fakeEnvRepo{"BITRISE_PULL_REQUEST": tt.prNumber}}
			assert.Equal(t, tt.want, s.isPRBuild())
		})
	}
}

func Test_getRemoteURL(t *testing.T) {
	factory := &fakeCommandFactory{
		responses: map[string]string{
			"get-url": "git@github.com:org/repo.git",
		},
	}
	s := Step{commandFactory: factory}

	url, err := s.getRemoteURL()
	require.NoError(t, err)
	assert.Equal(t, "git@github.com:org/repo.git", url)
}

func Test_isForkPR(t *testing.T) {
	tests := []struct {
		name      string
		repoURL   string
		prRepoURL string
		want      bool
	}{
		{
			name:      "not a PR build",
			repoURL:   "https://github.com/org/repo.git",
			prRepoURL: "",
			want:      false,
		},
		{
			name:      "PR from same repo",
			repoURL:   "https://github.com/org/repo.git",
			prRepoURL: "https://github.com/org/repo.git",
			want:      false,
		},
		{
			name:      "PR from fork",
			repoURL:   "https://github.com/org/repo.git",
			prRepoURL: "https://github.com/contributor/repo.git",
			want:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Step{envRepo: fakeEnvRepo{
				"BITRISEIO_BASE_REPOSITORY_URL":         tt.repoURL,
				"BITRISEIO_PULL_REQUEST_REPOSITORY_URL": tt.prRepoURL,
			}}
			assert.Equal(t, tt.want, s.isForkPR())
		})
	}
}

type fakeInputParser struct{ input Input }

func (p fakeInputParser) Parse(input interface{}) error {
	*(input.(*Input)) = p.input
	return nil
}

// setURLCalls returns the URL argument of every recorded "git remote set-url origin <url>" call.
func setURLCalls(f *fakeCommandFactory) []string {
	var urls []string
	for _, c := range f.calls {
		if c.args[0] == "remote" && c.args[1] == "set-url" && c.args[2] == "origin" {
			urls = append(urls, c.args[3])
		}
	}
	return urls
}

func Test_Run_RestoresOriginalRemoteURL(t *testing.T) {
	const sshURL = "git@github.com:org/repo.git"
	const httpsURL = "https://github.com/org/repo.git"

	// None of the cases are PR builds, so Run returns before any fetch or push.
	tests := []struct {
		name             string
		currentRemoteURL string // what `git remote get-url origin` returns when the step starts
		input            Input
		wantErr          bool
		wantSetCalls     []string // URLs passed to `git remote set-url origin`, in order
	}{
		{
			name:             "SSH origin overridden with HTTPS, step skips: origin set back to SSH",
			currentRemoteURL: sshURL,
			input:            Input{GitRemoteURL: httpsURL, GitToken: "token"},
			wantSetCalls:     []string{httpsURL, sshURL},
		},
		{
			name:             "SSH origin overridden with HTTPS, step fails on missing token: origin set back to SSH",
			currentRemoteURL: sshURL,
			input:            Input{GitRemoteURL: httpsURL},
			wantErr:          true,
			wantSetCalls:     []string{httpsURL, sshURL},
		},
		{
			name:             "git_remote_url equals current origin: origin untouched",
			currentRemoteURL: sshURL,
			input:            Input{GitRemoteURL: sshURL},
			wantSetCalls:     nil,
		},
		{
			name:             "git_remote_url empty: origin untouched",
			currentRemoteURL: sshURL,
			input:            Input{},
			wantSetCalls:     nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			factory := &fakeCommandFactory{responses: map[string]string{"get-url": tt.currentRemoteURL}}
			s := New(log.NewLogger(), fakeInputParser{input: tt.input}, factory, fakeEnvRepo{})

			_, err := s.Run()
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantSetCalls, setURLCalls(factory))
		})
	}
}
