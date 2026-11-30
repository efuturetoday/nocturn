package openai_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/efuturetoday/nocturn/agentkit"
	"github.com/efuturetoday/nocturn/agentkit/openai"
)

// pngBytes is the start of a PNG, enough for its type to be read from it.
var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

// drawServer is a fake endpoint: it records every request and answers with answer.
type drawServer struct {
	mu       sync.Mutex
	paths    []string
	bodies   [][]byte
	types    []string
	auth     []string
	status   int
	answer   string
	requests int
}

func (d *drawServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		d.mu.Lock()
		d.paths = append(d.paths, r.URL.Path)
		d.bodies = append(d.bodies, body)
		d.types = append(d.types, r.Header.Get("Content-Type"))
		d.auth = append(d.auth, r.Header.Get("Authorization"))
		d.requests++
		status, answer := d.status, d.answer
		d.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
		}
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func chatAnswer(cost string) string {
	url := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	return `{"choices":[{"message":{"content":"A lighthouse.","images":[{"type":"image_url","image_url":{"url":"` + url + `"}}]},"finish_reason":"stop"}],"usage":{"cost":` + cost + `}}`
}

func newImageClient(t *testing.T, url string, api openai.ImageAPI) *openai.ImageClient {
	t.Helper()
	c, err := openai.NewImageClient(url, "key", "img-model", api)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestImageClient_Chat_OneCompletionPerPictureWithTheCostReported(t *testing.T) {
	d := &drawServer{answer: chatAnswer("0.04")}
	srv := d.start(t)
	c := newImageClient(t, srv.URL, openai.ImagesInChat)

	res, err := c.Make(context.Background(), openai.ImageRequest{Prompt: "a lighthouse", Shape: openai.ShapeLandscape, N: 2})
	if err != nil {
		t.Fatalf("Make: %v", err)
	}
	if len(res.Images) != 2 || res.Images[0].MIME != "image/png" || string(res.Images[0].Data) != string(pngBytes) {
		t.Fatalf("images %+v, want two PNGs", res.Images)
	}
	if !res.Costed || res.Cost != 0.08 {
		t.Fatalf("cost %v (%v), want the two reported costs summed", res.Cost, res.Costed)
	}
	if d.requests != 2 || d.paths[0] != "/v1/chat/completions" || d.auth[0] != "Bearer key" {
		t.Fatalf("requests %d to %v with %v", d.requests, d.paths, d.auth)
	}
	var req struct {
		Model       string   `json:"model"`
		Modalities  []string `json:"modalities"`
		ImageConfig struct {
			AspectRatio string `json:"aspect_ratio"`
		} `json:"image_config"`
		Messages []struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(d.bodies[0], &req); err != nil {
		t.Fatal(err)
	}
	if req.Model != "img-model" || strings.Join(req.Modalities, ",") != "image,text" || req.ImageConfig.AspectRatio != "3:2" {
		t.Fatalf("request %s", d.bodies[0])
	}
	if req.Messages[0].Content[0].Text != "a lighthouse" {
		t.Fatalf("the prompt is not the message: %s", d.bodies[0])
	}
}

func TestImageClient_Chat_AnEditSendsThePictureAndTheMask(t *testing.T) {
	d := &drawServer{answer: chatAnswer("0.04")}
	srv := d.start(t)
	c := newImageClient(t, srv.URL, openai.ImagesInChat)

	in := agentkit.Image{MIME: "image/png", Data: pngBytes}
	if _, err := c.Make(context.Background(), openai.ImageRequest{Prompt: "darker", Inputs: []agentkit.Image{in}, Mask: &in}); err != nil {
		t.Fatalf("Make: %v", err)
	}
	body := string(d.bodies[0])
	if strings.Count(body, `"type":"image_url"`) != 2 || !strings.Contains(body, "mask") {
		t.Fatalf("an edit sent %s, want the picture, the mask and what the mask means", body)
	}
}

func TestImageClient_RefusesWhatItWouldHaveToFetch(t *testing.T) {
	for name, tc := range map[string]struct {
		api    openai.ImageAPI
		answer string
	}{
		"a chat answer's link": {openai.ImagesInChat, `{"choices":[{"message":{"images":[{"image_url":{"url":"https://cdn.example/x.png"}}]},"finish_reason":"stop"}]}`},
		"an Images API link":   {openai.ImagesEndpoint, `{"data":[{"url":"https://cdn.example/x.png"}]}`},
		"no picture at all":    {openai.ImagesInChat, `{"choices":[{"message":{"content":"I cannot draw."},"finish_reason":"stop"}]}`},
		"a refusal":            {openai.ImagesInChat, `{"error":{"message":"insufficient credits"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			d := &drawServer{answer: tc.answer}
			if name == "a refusal" {
				d.status = http.StatusPaymentRequired
			}
			srv := d.start(t)
			c := newImageClient(t, srv.URL, tc.api)
			_, err := c.Make(context.Background(), openai.ImageRequest{Prompt: "x"})
			if err == nil {
				t.Fatal("Make took it")
			}
			if name == "a refusal" && !strings.Contains(err.Error(), "insufficient credits") {
				t.Fatalf("err %v, want the endpoint's own words", err)
			}
		})
	}
}

func TestImageClient_ImagesAPI_GenerationsAndEdits(t *testing.T) {
	d := &drawServer{answer: `{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(pngBytes) + `"}]}`}
	srv := d.start(t)
	c := newImageClient(t, srv.URL, openai.ImagesEndpoint)

	res, err := c.Make(context.Background(), openai.ImageRequest{Prompt: "a fox", Shape: openai.ShapePortrait})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if res.Costed || len(res.Images) != 1 || res.Images[0].MIME != "image/png" {
		t.Fatalf("generated %+v", res)
	}
	if d.paths[0] != "/v1/images/generations" || !strings.Contains(string(d.bodies[0]), `"size":"1024x1536"`) {
		t.Fatalf("generation sent %s to %s", d.bodies[0], d.paths[0])
	}

	in := agentkit.Image{MIME: "image/png", Data: pngBytes}
	if _, err := c.Make(context.Background(), openai.ImageRequest{Prompt: "red fox", Inputs: []agentkit.Image{in, in}, Mask: &in}); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if d.paths[1] != "/v1/images/edits" || !strings.HasPrefix(d.types[1], "multipart/form-data") {
		t.Fatalf("edit went to %s as %s", d.paths[1], d.types[1])
	}
	form := string(d.bodies[1])
	if strings.Count(form, `name="image[]"`) != 2 || !strings.Contains(form, `name="mask"`) || !strings.Contains(form, "red fox") {
		t.Fatalf("edit form %q", form)
	}
}

func TestImageClient_RefusesARequestItCannotMake(t *testing.T) {
	if _, err := openai.NewImageClient("http://x", "k", "m", "guess"); err == nil {
		t.Fatal("an image API nobody named was taken")
	}
	c := newImageClient(t, "http://127.0.0.1:1", openai.ImagesInChat)
	for name, r := range map[string]openai.ImageRequest{
		"no prompt":         {},
		"too many":          {Prompt: "x", N: openai.MaxImages + 1},
		"a shape":           {Prompt: "x", Shape: "round"},
		"a mask on nothing": {Prompt: "x", Mask: &agentkit.Image{MIME: "image/png", Data: pngBytes}},
	} {
		if _, err := c.Make(context.Background(), r); err == nil {
			t.Errorf("%s: Make took it", name)
		}
	}
}
