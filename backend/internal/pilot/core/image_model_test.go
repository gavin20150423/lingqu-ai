package core

import "testing"

func TestIsImageGenerationModelMatchesRealImageFamilies(t *testing.T) {
	for _, model := range []string{
		"gpt-image-1",
		"gpt-image-2",
		"imagen-3",
		"imagen-4.0-generate-001",
		"gemini-2.5-flash-image",
		"gemini-2.5-flash-image-preview",
		"dall-e-3",
		"dalle",
		"image",
		"gpt_image_2",
	} {
		if !IsImageGenerationModel(model) {
			t.Fatalf("IsImageGenerationModel(%q) = false, want true", model)
		}
	}
}

func TestIsImageGenerationModelRejectsChatModelsAndLookalikes(t *testing.T) {
	// imageproxy / imagecache 这类别名过去会被子串匹配误判成图像模型。
	for _, model := range []string{
		"",
		"gpt-5.6-sol",
		"gpt-5.6-terra",
		"claude-sonnet-4-5",
		"gemini-2.5-pro",
		"imageproxy",
		"my-imageproxy-relay",
		"图片模型",
	} {
		if IsImageGenerationModel(model) {
			t.Fatalf("IsImageGenerationModel(%q) = true, want false", model)
		}
	}
}
