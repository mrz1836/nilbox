package devtools_test

import (
	"bytes"
	"context"
	"image/png"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mrz1836/nilbox/internal/devtools"
	"github.com/mrz1836/nilbox/internal/github"
)

func TestSamplePicturesAreSmallPNGs(t *testing.T) {
	t.Parallel()

	pictures := devtools.SamplePictures{}

	for _, fetch := range []func() (*github.Avatar, error){
		func() (*github.Avatar, error) { return pictures.FetchLoginAvatar(t.Context(), "river-otter") },
		func() (*github.Avatar, error) { return pictures.FetchLoginAvatar(t.Context(), "dependabot[bot]") },
		func() (*github.Avatar, error) { return pictures.FetchLoginAvatar(t.Context(), "") },
		func() (*github.Avatar, error) {
			return pictures.FetchAvatar(t.Context(), "https://"+github.DefaultAvatarHost+"/in/1001?v=4")
		},
		func() (*github.Avatar, error) { return pictures.FetchAvatar(t.Context(), "not a URL at all") },
	} {
		picture, err := fetch()
		require.NoError(t, err)

		assert.Equal(t, "image/png", picture.ContentType)
		assert.Equal(t, "image/png", http.DetectContentType(picture.Data), "the avatar host's own sniffing takes it")
		assert.Less(t, len(picture.Data), 4096, "a few hundred bytes")

		img, err := png.Decode(bytes.NewReader(picture.Data))
		require.NoError(t, err)
		assert.Equal(t, 64, img.Bounds().Dx())
		assert.Equal(t, 64, img.Bounds().Dy())
	}
}

func TestSamplePicturesAreTheSameForTheSameName(t *testing.T) {
	t.Parallel()

	ctx, pictures := t.Context(), devtools.SamplePictures{}

	first, err := pictures.FetchLoginAvatar(ctx, "night-owl")
	require.NoError(t, err)

	again, err := pictures.FetchLoginAvatar(ctx, "Night-Owl")
	require.NoError(t, err)
	assert.Equal(t, first, again, "a login is a login, whatever its case")

	other, err := pictures.FetchLoginAvatar(ctx, "red-panda")
	require.NoError(t, err)
	assert.NotEqual(t, first.Data, other.Data, "another login, another picture")

	byURL, err := pictures.FetchAvatar(ctx, "https://"+github.DefaultAvatarHost+"/in/1002?v=4")
	require.NoError(t, err)

	byURLAgain, err := pictures.FetchAvatar(ctx, "https://"+github.DefaultAvatarHost+"/in/1002?v=4")
	require.NoError(t, err)
	assert.Equal(t, byURL, byURLAgain)
}

func TestSamplePicturesStopWithTheirContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := devtools.SamplePictures{}.FetchLoginAvatar(ctx, "river-otter")
	require.ErrorIs(t, err, context.Canceled)

	_, err = devtools.SamplePictures{}.FetchAvatar(ctx, "https://"+github.DefaultAvatarHost+"/in/1001?v=4")
	require.ErrorIs(t, err, context.Canceled)
}
