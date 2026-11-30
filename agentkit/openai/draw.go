package openai

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"sync"

	"github.com/efuturetoday/nocturn/agentkit"
)

// ImageAPI is how an endpoint is asked for a picture. Which one an endpoint offers is its owner's to
// say: OpenRouter makes images in a chat completion and has no Images API, OpenAI has both.
type ImageAPI string

const (
	// ImagesInChat asks a chat completion with modalities ["image", "text"] and reads the pictures
	// from the answer's message, as OpenRouter returns them: data URLs in message.images.
	ImagesInChat ImageAPI = "chat"
	// ImagesEndpoint asks the Images API: POST /images/generations for a new picture, POST
	// /images/edits (multipart) for one made from the pictures it is given.
	ImagesEndpoint ImageAPI = "images"
)

// Shape is the outline of the picture asked for.
type Shape string

const (
	ShapeSquare    Shape = "square"
	ShapeLandscape Shape = "landscape"
	ShapePortrait  Shape = "portrait"
)

// shapes is each Shape as the Images API names a size and a chat completion an aspect ratio.
var shapes = map[Shape]struct{ size, aspect string }{
	ShapeSquare:    {"1024x1024", "1:1"},
	ShapeLandscape: {"1536x1024", "3:2"},
	ShapePortrait:  {"1024x1536", "2:3"},
}

// MaxImages is the most pictures one request asks for.
const MaxImages = 4

// maxPictureBytes bounds what is read of an answer that carries pictures: four large PNGs in base64
// with room to spare. What a picture may be once decoded is the consumer's limit.
const maxPictureBytes = 64 << 20

// ImageRequest is one request for pictures.
type ImageRequest struct {
	Prompt string
	// Shape is the picture's outline; "" is square for a new picture and the input's own for one made
	// from inputs.
	Shape Shape
	// N is how many pictures to make, 1 to MaxImages; 0 is one.
	N int
	// Inputs are the pictures to make the new ones from, with their Data; none makes a new picture.
	Inputs []agentkit.Image
	// Mask, with its Data, is where to change the first input: its transparent pixels. Nil changes
	// what the prompt says, wherever it is.
	Mask *agentkit.Image
}

// ImageResult is what an endpoint made: the pictures, with their bytes and the type those bytes
// have, what the model said beside them (a chat completion may), and what the endpoint said it cost.
type ImageResult struct {
	Images []agentkit.Image
	Text   string
	// Cost is the price in US dollars the endpoint reported, when Costed. OpenRouter reports one with
	// every completion; the Images API reports none.
	Cost   float64
	Costed bool
}

// ImageClient makes pictures on an OpenAI-compatible endpoint, by the ImageAPI its owner says it
// offers. It holds no connection, so one ImageClient serves concurrent calls. It speaks HTTP itself,
// as the Transcriber does, and fetches nothing it was not sent: an answer that links to a picture
// instead of carrying it is refused, because following the link would be a request to a host nobody
// chose.
type ImageClient struct {
	client *http.Client
	base   string
	apiKey string
	model  string
	api    ImageAPI
}

// ImageOption configures an ImageClient.
type ImageOption func(*ImageClient)

// WithImageHTTPClient sets the client requests are sent with (default http.DefaultClient). A nil
// client is ignored.
func WithImageHTTPClient(c *http.Client) ImageOption {
	return func(ic *ImageClient) {
		if c != nil {
			ic.client = c
		}
	}
}

// NewImageClient builds an ImageClient for the endpoint at baseURL, as New takes it (its /v1 path is
// appended), authenticated with apiKey, running model, asked by api.
func NewImageClient(baseURL, apiKey, model string, api ImageAPI, opts ...ImageOption) (*ImageClient, error) {
	if api != ImagesInChat && api != ImagesEndpoint {
		return nil, fmt.Errorf("openai: image API %q: want %q or %q", api, ImagesInChat, ImagesEndpoint)
	}
	if model == "" {
		return nil, errors.New("openai: no image model")
	}
	c := &ImageClient{client: http.DefaultClient, base: strings.TrimRight(baseURL, "/") + "/v1", apiKey: apiKey, model: model, api: api}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// Make asks for the pictures r describes. An answer without a picture is an error, as is one cut
// short: a person was asked to pay for a picture, and none is not a picture.
func (c *ImageClient) Make(ctx context.Context, r ImageRequest) (ImageResult, error) {
	if strings.TrimSpace(r.Prompt) == "" {
		return ImageResult{}, errors.New("openai: an image needs a prompt")
	}
	if r.N == 0 {
		r.N = 1
	}
	if r.N < 1 || r.N > MaxImages {
		return ImageResult{}, fmt.Errorf("openai: %d images: ask for 1 to %d", r.N, MaxImages)
	}
	if r.Shape == "" && len(r.Inputs) == 0 {
		r.Shape = ShapeSquare
	}
	if _, ok := shapes[r.Shape]; !ok && r.Shape != "" {
		return ImageResult{}, fmt.Errorf("openai: shape %q: want square, landscape or portrait", r.Shape)
	}
	if r.Mask != nil && len(r.Inputs) == 0 {
		return ImageResult{}, errors.New("openai: a mask needs a picture to change")
	}
	var res ImageResult
	var err error
	if c.api == ImagesEndpoint {
		res, err = c.images(ctx, r)
	} else {
		res, err = c.chats(ctx, r)
	}
	if err != nil {
		return ImageResult{}, err
	}
	if len(res.Images) == 0 {
		return ImageResult{}, errors.New("openai: image: the answer carries no picture")
	}
	return res, nil
}

// chats asks one chat completion per picture, all at once: a chat completion makes one.
func (c *ImageClient) chats(ctx context.Context, r ImageRequest) (ImageResult, error) {
	results := make([]ImageResult, r.N)
	errs := make([]error, r.N)
	var wg sync.WaitGroup
	for i := range r.N {
		wg.Go(func() { results[i], errs[i] = c.chat(ctx, r) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return ImageResult{}, err
	}
	var out ImageResult
	var texts []string
	for _, res := range results {
		out.Images = append(out.Images, res.Images...)
		out.Cost += res.Cost
		out.Costed = out.Costed || res.Costed
		if res.Text != "" {
			texts = append(texts, res.Text)
		}
	}
	out.Text = strings.Join(texts, "\n")
	return out, nil
}

// maskNote is the text beside a mask in a chat completion, which has no field for one.
const maskNote = "The last image is a mask: change the first image only where the mask is transparent."

type drawRequest struct {
	Model       string        `json:"model"`
	Messages    []drawMessage `json:"messages"`
	Modalities  []string      `json:"modalities"`
	ImageConfig *imageConfig  `json:"image_config,omitempty"`
}

type drawMessage struct {
	Role    string     `json:"role"`
	Content []drawPart `json:"content"`
}

type drawPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *imageURL `json:"image_url,omitempty"`
}

type imageURL struct {
	URL string `json:"url"`
}

type imageConfig struct {
	AspectRatio string `json:"aspect_ratio"`
}

type drawAnswer struct {
	Choices []struct {
		Message struct {
			Content *string `json:"content"`
			Images  []struct {
				ImageURL imageURL `json:"image_url"`
			} `json:"images"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		Cost *float64 `json:"cost"`
	} `json:"usage"`
	Error *apiError `json:"error"`
}

func (c *ImageClient) chat(ctx context.Context, r ImageRequest) (ImageResult, error) {
	parts := []drawPart{{Type: "text", Text: r.Prompt}}
	for _, img := range r.Inputs {
		parts = append(parts, drawPart{Type: "image_url", ImageURL: &imageURL{URL: dataURL(img)}})
	}
	if r.Mask != nil {
		parts = append(parts, drawPart{Type: "image_url", ImageURL: &imageURL{URL: dataURL(*r.Mask)}}, drawPart{Type: "text", Text: maskNote})
	}
	req := drawRequest{Model: c.model, Messages: []drawMessage{{Role: "user", Content: parts}}, Modalities: []string{"image", "text"}}
	if r.Shape != "" {
		req.ImageConfig = &imageConfig{AspectRatio: shapes[r.Shape].aspect}
	}
	body, err := json.Marshal(req)
	if err != nil {
		return ImageResult{}, fmt.Errorf("openai: %w", err)
	}
	var answer drawAnswer
	if err := c.post(ctx, "/chat/completions", "application/json", body, &answer, func() *apiError { return answer.Error }); err != nil {
		return ImageResult{}, err
	}
	if len(answer.Choices) == 0 {
		return ImageResult{}, errors.New("openai: image: no answer")
	}
	choice := answer.Choices[0]
	switch choice.FinishReason {
	case "", "stop":
	default:
		return ImageResult{}, fmt.Errorf("openai: image: the answer stopped early (%s)", choice.FinishReason)
	}
	var res ImageResult
	for _, img := range choice.Message.Images {
		data, err := fromDataURL(img.ImageURL.URL)
		if err != nil {
			return ImageResult{}, err
		}
		res.Images = append(res.Images, picture(data))
	}
	if choice.Message.Content != nil {
		res.Text = strings.TrimSpace(*choice.Message.Content)
	}
	if answer.Usage != nil && answer.Usage.Cost != nil {
		res.Cost, res.Costed = *answer.Usage.Cost, true
	}
	return res, nil
}

type generationRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	N      int    `json:"n"`
	Size   string `json:"size"`
}

type imagesAnswer struct {
	Data []struct {
		B64JSON string `json:"b64_json"`
		URL     string `json:"url"`
	} `json:"data"`
	Error *apiError `json:"error"`
}

// images asks the Images API: generations for a new picture, edits for one made from inputs.
func (c *ImageClient) images(ctx context.Context, r ImageRequest) (ImageResult, error) {
	var answer imagesAnswer
	answered := func() *apiError { return answer.Error }
	size := cmp.Or(shapes[r.Shape].size, "auto") // an edit keeps its input's outline
	if len(r.Inputs) == 0 {
		body, err := json.Marshal(generationRequest{Model: c.model, Prompt: r.Prompt, N: r.N, Size: size})
		if err != nil {
			return ImageResult{}, fmt.Errorf("openai: %w", err)
		}
		if err := c.post(ctx, "/images/generations", "application/json", body, &answer, answered); err != nil {
			return ImageResult{}, err
		}
	} else {
		body, kind, err := editForm(c.model, r, size)
		if err != nil {
			return ImageResult{}, err
		}
		if err := c.post(ctx, "/images/edits", kind, body, &answer, answered); err != nil {
			return ImageResult{}, err
		}
	}
	var res ImageResult
	for _, d := range answer.Data {
		if d.B64JSON == "" {
			return ImageResult{}, errors.New("openai: image: the answer links to the picture instead of carrying it")
		}
		data, err := base64.StdEncoding.DecodeString(d.B64JSON)
		if err != nil {
			return ImageResult{}, fmt.Errorf("openai: image: %w", err)
		}
		res.Images = append(res.Images, picture(data))
	}
	return res, nil
}

// editForm is an Images API edit as the multipart form it is sent as: several pictures go as
// image[], one as image, as the endpoint names them.
func editForm(model string, r ImageRequest, size string) ([]byte, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fields := [][2]string{{"model", model}, {"prompt", r.Prompt}, {"n", fmt.Sprint(r.N)}, {"size", size}}
	for _, f := range fields {
		if err := w.WriteField(f[0], f[1]); err != nil {
			return nil, "", fmt.Errorf("openai: %w", err)
		}
	}
	name := "image"
	if len(r.Inputs) > 1 {
		name = "image[]"
	}
	for i, img := range r.Inputs {
		if err := formFile(w, name, fmt.Sprintf("image-%d", i+1), img); err != nil {
			return nil, "", err
		}
	}
	if r.Mask != nil {
		if err := formFile(w, "mask", "mask", *r.Mask); err != nil {
			return nil, "", err
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", fmt.Errorf("openai: %w", err)
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

// formFile adds one picture to a form, with its type, which the endpoint reads to take it.
func formFile(w *multipart.Writer, field, name string, img agentkit.Image) error {
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, name+extension(img.MIME)))
	h.Set("Content-Type", img.MIME)
	part, err := w.CreatePart(h)
	if err != nil {
		return fmt.Errorf("openai: %w", err)
	}
	if _, err := part.Write(img.Data); err != nil {
		return fmt.Errorf("openai: %w", err)
	}
	return nil
}

func extension(mime string) string {
	switch mime {
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	default:
		return ".png"
	}
}

// post sends one request and decodes the answer into out; a refusal is the endpoint's own error,
// read from out through refused.
func (c *ImageClient) post(ctx context.Context, path, kind string, body []byte, out any, refused func() *apiError) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("openai: %w", err)
	}
	req.Header.Set("Content-Type", kind)
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	res, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("openai: image: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxPictureBytes+1))
	if err != nil {
		return fmt.Errorf("openai: image: %w", err)
	}
	if len(raw) > maxPictureBytes {
		return fmt.Errorf("openai: image: the answer is larger than %d bytes", maxPictureBytes)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("openai: image: HTTP %d, an answer that is not JSON", res.StatusCode)
	}
	if e := refused(); res.StatusCode != http.StatusOK || e != nil {
		if e == nil {
			return fmt.Errorf("openai: image: HTTP %d", res.StatusCode)
		}
		return fmt.Errorf("openai: image: HTTP %d: %s", res.StatusCode, e.Message)
	}
	return nil
}

// dataURL is a picture inline, as a chat completion takes it.
func dataURL(img agentkit.Image) string {
	return "data:" + img.MIME + ";base64," + base64.StdEncoding.EncodeToString(img.Data)
}

// fromDataURL is the bytes of a picture an answer carries inline. Anything but a base64 data URL is
// refused: a link is a picture somewhere else.
func fromDataURL(u string) ([]byte, error) {
	rest, ok := strings.CutPrefix(u, "data:")
	if !ok {
		return nil, errors.New("openai: image: the answer links to the picture instead of carrying it")
	}
	meta, payload, ok := strings.Cut(rest, ",")
	if !ok || !strings.HasSuffix(meta, ";base64") {
		return nil, errors.New("openai: image: a data URL that is not base64")
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, fmt.Errorf("openai: image: %w", err)
	}
	return data, nil
}

// picture is bytes an endpoint returned, with the type the bytes themselves say, not the one the
// answer claimed.
func picture(data []byte) agentkit.Image {
	return agentkit.Image{MIME: http.DetectContentType(data), Data: data}
}
