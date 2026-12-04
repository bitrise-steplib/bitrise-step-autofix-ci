package step

import (
	"slices"
	"strings"
	"testing"

	"github.com/bitrise-io/go-utils/v2/command"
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

// fakeRemote is a command.Factory that models origin's stored URL and git's url.<base>.insteadOf rewriting.
// `git remote set-url` takes effect when the command is created, which is fine because Run runs each command right away.
type fakeRemote struct {
	configuredURL string                  // remote.origin.url as stored in git config
	rewrite       func(url string) string // insteadOf rewrite applied by `git remote get-url`; nil means none
	setCalls      []string                // URLs passed to `git remote set-url origin`, in order
}

func (f *fakeRemote) Create(_ string, args []string, _ *command.Opts) command.Command {
	switch {
	case slices.Equal(args, []string{"config", "--get", "remote.origin.url"}):
		return &noopCommand{output: f.configuredURL}
	case slices.Equal(args, []string{"remote", "get-url", "origin"}):
		if f.rewrite == nil {
			return &noopCommand{output: f.configuredURL}
		}
		return &noopCommand{output: f.rewrite(f.configuredURL)}
	case len(args) == 4 && args[0] == "remote" && args[1] == "set-url":
		f.configuredURL = args[3]
		f.setCalls = append(f.setCalls, args[3])
	}
	return &noopCommand{}
}

func Test_Run_RestoresOriginalRemoteURL(t *testing.T) {
	const sshURL = "git@github.com:org/repo.git"
	const httpsURL = "https://github.com/org/repo.git"

	// Simulates `url."https://x-token@github.com/".insteadOf https://github.com/`.
	addTokenToHTTPS := func(url string) string {
		return strings.Replace(url, "https://github.com/", "https://x-token@github.com/", 1)
	}
	// Simulates `url."git@github.com:".insteadOf https://github.com/`.
	httpsToSSH := func(url string) string {
		return strings.Replace(url, "https://github.com/", "git@github.com:", 1)
	}

	// None of the cases are PR builds, so Run returns before any fetch or push.
	tests := []struct {
		name          string
		configuredURL string                  // origin's stored URL when the step starts
		rewrite       func(url string) string // insteadOf rewrite; nil means none
		input         Input
		wantErr       bool
		wantSetCalls  []string // URLs passed to `git remote set-url origin`, in order
	}{
		{
			name:          "SSH origin overridden with HTTPS, step skips: origin set back to SSH",
			configuredURL: sshURL,
			input:         Input{GitRemoteURL: httpsURL, GitToken: "token"},
			wantSetCalls:  []string{httpsURL, sshURL},
		},
		{
			name:          "SSH origin overridden with HTTPS, step fails on missing token: origin set back to SSH",
			configuredURL: sshURL,
			input:         Input{GitRemoteURL: httpsURL},
			wantErr:       true,
			wantSetCalls:  []string{httpsURL, sshURL},
		},
		{
			name:          "git_remote_url equals current origin: origin untouched",
			configuredURL: sshURL,
			input:         Input{GitRemoteURL: sshURL},
			wantSetCalls:  nil,
		},
		{
			name:          "git_remote_url empty: origin untouched",
			configuredURL: sshURL,
			input:         Input{},
			wantSetCalls:  nil,
		},
		{
			name:          "insteadOf adds a token to HTTPS: origin set back to the stored URL, not the rewritten one",
			configuredURL: httpsURL,
			rewrite:       addTokenToHTTPS,
			input:         Input{GitRemoteURL: sshURL},
			wantSetCalls:  []string{sshURL, httpsURL},
		},
		{
			name:          "insteadOf rewrites the HTTPS override to SSH: treated as SSH, so no token needed",
			configuredURL: sshURL,
			rewrite:       httpsToSSH,
			input:         Input{GitRemoteURL: httpsURL},
			wantSetCalls:  []string{httpsURL, sshURL},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			remote := &fakeRemote{configuredURL: tt.configuredURL, rewrite: tt.rewrite}
			s := New(log.NewLogger(), fakeInputParser{input: tt.input}, remote, fakeEnvRepo{})

			_, err := s.Run()
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantSetCalls, remote.setCalls)
			assert.Equal(t, tt.configuredURL, remote.configuredURL, "origin's stored URL changed")
		})
	}
}
