// Fork: MioRouter (api.miorouter.com, vendor mtree) unified Type-61 hybrid plugin
// covering 34 asynchronous video/super-resolution/image/prompt-optimization task
// models and 6 synchronous/streaming chat models via meta.relay.

const MAX_INPUT_IMAGE_BYTES = 20 * 1024 * 1024;
const MAX_LORA_ITEMS = 3;
const MAX_SEED = 2147483647;
const MAX_IMAGE_N = 128;
const MAX_DURATION_SECONDS = 3600;
const BERRY_RATIOS = ["adaptive", "16:9", "4:3", "1:1", "3:4", "9:16"];

const VIDEO_MODEL_SPECS = {
  "Berry1.0": {
    kind: "berry",
    resolutions: ["480p", "720p", "1080p"],
    defaultResolution: "1080p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
  },
  "Berry1.0_SD": {
    kind: "berry",
    resolutions: ["720p", "1080p", "2k", "4k"],
    defaultResolution: "1080p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
  },
  "Berry1.0_HD": {
    kind: "berry",
    resolutions: ["1080p", "2k", "4k"],
    defaultResolution: "1080p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
  },
  "Berry1.0_FHD": {
    kind: "berry",
    resolutions: ["2k", "4k"],
    defaultResolution: "2k",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
  },
  "Berry1.0_Turbo": {
    kind: "berry",
    resolutions: ["480p", "720p", "1080p"],
    defaultResolution: "1080p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
  },
  "Berry1.0_SD_Turbo": {
    kind: "berry",
    resolutions: ["720p", "1080p", "2k", "4k"],
    defaultResolution: "1080p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
  },
  "Berry1.0_HD_Turbo": {
    kind: "berry",
    resolutions: ["1080p", "2k", "4k"],
    defaultResolution: "1080p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
  },
  "Berry1.0_FHD_Turbo": {
    kind: "berry",
    resolutions: ["2k", "4k"],
    defaultResolution: "2k",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
  },
  "Strawberry1.0": {
    kind: "berry",
    resolutions: ["480p", "720p", "1080p"],
    defaultResolution: "1080p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
  },
  "Strawberry1.0_SD": {
    kind: "berry",
    resolutions: ["720p", "1080p", "2k", "4k"],
    defaultResolution: "1080p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
  },
  "Strawberry1.0_HD": {
    kind: "berry",
    resolutions: ["1080p", "2k", "4k"],
    defaultResolution: "1080p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
  },
  "Strawberry1.0_FHD": {
    kind: "berry",
    resolutions: ["2k", "4k"],
    defaultResolution: "2k",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
  },
  "Strawberry1.0_Turbo": {
    kind: "berry",
    resolutions: ["480p", "720p", "1080p"],
    defaultResolution: "1080p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
    separateInputSeconds: true,
  },
  "Strawberry1.0_SD_Turbo": {
    kind: "berry",
    resolutions: ["720p", "1080p", "2k", "4k"],
    defaultResolution: "1080p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
    separateInputSeconds: true,
  },
  "Strawberry1.0_HD_Turbo": {
    kind: "berry",
    resolutions: ["1080p", "2k", "4k"],
    defaultResolution: "1080p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
    separateInputSeconds: true,
  },
  "Strawberry1.0_FHD_Turbo": {
    kind: "berry",
    resolutions: ["2k", "4k"],
    defaultResolution: "2k",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
    allowsAutoDuration: true,
    referenceVideoMaxReserve: 15,
    separateInputSeconds: true,
  },
  "Berry0.2_i2v_pro": {
    kind: "i2v_video",
    seedZeroRandom: true,
    resolutions: ["480p", "720p"],
    defaultResolution: "480p",
    minDuration: 1,
    maxDuration: 30,
    defaultDuration: 5,
  },
  "Berry0.2_i2v_lora": {
    kind: "lora",
    seedZeroRandom: true,
    resolutions: ["480p", "720p"],
    defaultResolution: "480p",
    minDuration: 1,
    maxDuration: 30,
    defaultDuration: 5,
  },
  "Berry0.7_i2v_pro": {
    kind: "i2v_video",
    firstField: "first_frame",
    resolutions: ["720p", "1080p"],
    defaultResolution: "720p",
    minDuration: 2,
    maxDuration: 15,
    defaultDuration: 5,
    referenceVideoMaxReserve: 15,
  },
  "Berry0.7_i2v": {
    kind: "i2v_video",
    firstField: "first_frame",
    resolutions: ["720p", "1080p"],
    defaultResolution: "720p",
    minDuration: 2,
    maxDuration: 15,
    defaultDuration: 5,
    referenceVideoMaxReserve: 15,
  },
  "Berry0.7": {
    kind: "berry",
    resolutions: ["720p", "1080p"],
    defaultResolution: "720p",
    minDuration: 2,
    maxDuration: 15,
    defaultDuration: 5,
    referenceVideoMaxReserve: 15,
  },
  "Berry0.6_i2v_flash": {
    kind: "i2v_video",
    resolutions: ["720p", "1080p"],
    defaultResolution: "720p",
    minDuration: 2,
    maxDuration: 15,
    defaultDuration: 5,
    audioBilled: true,
  },
  "Berry0.7_videoedit": {
    kind: "berry",
    resolutions: ["720p", "1080p"],
    defaultResolution: "720p",
    minDuration: 2,
    maxDuration: 15,
    defaultDuration: 5,
    referenceVideoMaxReserve: 15,
  },
  "Berry0.5_i2v_preview": {
    kind: "i2v_video",
    resolutions: ["480p", "720p", "1080p"],
    defaultResolution: "720p",
    minDuration: 2,
    maxDuration: 10,
    defaultDuration: 5,
  },
  "Blueberry1.1": {
    kind: "berry",
    resolutions: ["480p", "720p", "1080p"],
    defaultResolution: "720p",
    minDuration: 2,
    maxDuration: 30,
    defaultDuration: 5,
  },
  W_animate: {
    kind: "animate",
    seedZeroRandom: true,
    resolutions: ["480p", "720p"],
    defaultResolution: "720p",
    maxDuration: 30,
    fixedMaxReserve: true,
  },
  // Lowercase matches mulerouter so built-in plugins stay collision-free;
  // outbound MioRouter requests map wireName back to "Flashvsr".
  flashvsr: {
    kind: "flashvsr",
    wireName: "Flashvsr",
    resolutions: ["720p", "1080p", "2k", "4k"],
    defaultResolution: "1080p",
    maxDuration: 120,
    fixedMaxReserve: true,
  },
};

const IMAGE_MODEL_SPECS = {
  "Zimage2.0_pro": { kind: "flat_image", action: "text_to_image", minDim: 256, maxDim: 2560, defaultWidth: 1024, defaultHeight: 1024 },
  "Zimage1.0_pro": { kind: "flat_image", action: "text_to_image", minDim: 256, maxDim: 1536, defaultWidth: 1024, defaultHeight: 1536 },
  Quenepa_image_edit_pro: { kind: "edit_band", maxInputImages: 3 },
  "Quenepa_image_edit2.1_pro": { kind: "edit_band", maxInputImages: 3 },
  Faces_swap: { kind: "swap", secondField: "face_image" },
  Head_swap: { kind: "swap", secondField: "head_image" },
  "Quenepa_image_3.0": { kind: "image_3", resolutions: ["1k", "2k"], defaultResolution: "1k" },
  "Quenepa_image_3.0_pro": { kind: "image_3", resolutions: ["1k", "2k"], defaultResolution: "2k", resolutionBilled: true },
  "Quenepa-Image-2.1-pro": { kind: "flat_image", action: "text_to_image" },
  "Quenepa-Image-2.1-turbo": { kind: "flat_image", action: "text_to_image" },
};

const PROMPT_MODEL_SPECS = {
  "Zimage1.0_pro_prompt": { kind: "prompt_opt" },
  "Berry0.2_pro_prompt": { kind: "prompt_opt" },
};

const VIDEO_MODELS = Object.keys(VIDEO_MODEL_SPECS);
const IMAGE_MODELS = Object.keys(IMAGE_MODEL_SPECS);
const PROMPT_MODELS = Object.keys(PROMPT_MODEL_SPECS);
const TASK_MODELS = VIDEO_MODELS.concat(IMAGE_MODELS, PROMPT_MODELS);

const CHAT_FULL_MODELS = [
  "Papaya1.0",
  "Quenepa3.8_max",
  "Quenepa3.8_flash",
  "deepseek_v4_flash_0731",
  "deepseek_v4.1_flash",
];
const CHAT_NO_RESPONSES_MODELS = ["Quenepa_plus_character"];

const MODEL_BY_FOLD = {};
for (const model of TASK_MODELS) MODEL_BY_FOLD[model.toLowerCase()] = model;

const SECONDS_FIELD = {
  type: "number",
  unit: "second",
  description: { en: "Video generation unit price", zh: "视频生成单价" },
};
const INPUT_VIDEO_SECONDS_FIELD = {
  type: "number",
  unit: "second",
  description: { en: "Reference video input unit price", zh: "参考视频输入单价" },
};
const VSR_SECONDS_FIELD = {
  type: "number",
  unit: "second",
  description: { en: "Video super-resolution unit price", zh: "视频超分单价" },
};
const IMAGE_COUNT_FIELD = {
  type: "number",
  unit: "count",
  unitLabel: { en: "image", zh: "张" },
  description: { en: "Image generation unit price", zh: "图片生成单价" },
};
const INPUT_IMAGES_COUNT_FIELD = {
  type: "number",
  unit: "count",
  unitLabel: { en: "image", zh: "张" },
  description: { en: "Input image unit price", zh: "输入图片单价" },
};
const PROMPT_CALL_FIELD = {
  type: "number",
  unit: "count",
  unitLabel: { en: "call", zh: "次" },
  description: { en: "Prompt optimization unit price", zh: "提示词优化单价" },
};
const INPUT_IMAGES_BAND_FIELD = {
  enum: ["1", "2", "3"],
  enumLabels: {
    "1": { en: "1 input image", zh: "1 张输入图片" },
    "2": { en: "2 input images", zh: "2 张输入图片" },
    "3": { en: "3 input images", zh: "3 张输入图片" },
  },
  description: { en: "Input image count", zh: "输入图片数量" },
};
const VIDEO_RESOLUTION_DESCRIPTION = { en: "Output video resolution", zh: "输出视频分辨率" };
const IMAGE_RESOLUTION_DESCRIPTION = { en: "Output image resolution", zh: "输出图片分辨率" };

function resolutionField(resolutions, description) {
  const labels = {};
  for (const resolution of resolutions) labels[resolution] = { en: resolution, zh: resolution };
  return { enum: resolutions, enumLabels: labels, description: description || VIDEO_RESOLUTION_DESCRIPTION };
}

export const meta = {
  apiVersion: 1,
  key: "miorouter",
  name: { en: "MioRouter", zh: "MioRouter" },
  description: {
    en: "MioRouter (mtree) video generation, FlashVSR super-resolution, image generation/editing/swap, prompt optimization, and chat models",
    zh: "MioRouter（mtree）视频生成、FlashVSR 超分、图片生成/编辑/换脸换头、提示词优化与对话模型",
  },
  version: "1.2.1",
  author: { name: "AccelsRouter" },
  website: "https://miorouter.com/guides/en/docs/models",
  baseUrl: "https://api.miorouter.com",
  upstreams: ["vendor", "new_api"],
  fetchMode: "per_task",
  keyHint: { en: "MioRouter API Key", zh: "MioRouter API Key" },
  models: TASK_MODELS,
  relay: [
    { incoming_path: "/v1/chat/completions", upstream_path: "/vendors/mtree/{model}/v1/chat/completions", converter: "plugin", models: CHAT_FULL_MODELS },
    { incoming_path: "/v1/responses", upstream_path: "/vendors/mtree/{model}/v1/responses", converter: "plugin", models: CHAT_FULL_MODELS },
    { incoming_path: "/v1/messages", upstream_path: "/vendors/mtree/{model}/v1/messages", converter: "plugin", models: CHAT_FULL_MODELS },
    {
      incoming_path: "/v1beta/models/{model}:generateContent",
      upstream_path: "/vendors/mtree/{model}/v1/chat/completions",
      converter: "gemini_generate_content_to_openai_chat_completions+plugin",
      models: CHAT_FULL_MODELS,
    },
    { incoming_path: "/v1/chat/completions", upstream_path: "/vendors/mtree/{model}/v1/chat/completions", converter: "plugin", models: CHAT_NO_RESPONSES_MODELS },
    {
      incoming_path: "/v1/responses",
      upstream_path: "/vendors/mtree/{model}/v1/chat/completions",
      converter: "openai_responses_to_openai_chat_completions+plugin",
      models: CHAT_NO_RESPONSES_MODELS,
    },
    { incoming_path: "/v1/messages", upstream_path: "/vendors/mtree/{model}/v1/messages", converter: "plugin", models: CHAT_NO_RESPONSES_MODELS },
    {
      incoming_path: "/v1beta/models/{model}:generateContent",
      upstream_path: "/vendors/mtree/{model}/v1/chat/completions",
      converter: "gemini_generate_content_to_openai_chat_completions+plugin",
      models: CHAT_NO_RESPONSES_MODELS,
    },
  ],
  protocols: [
    { name: "openai_video", models: VIDEO_MODELS },
    { name: "openai_image", models: IMAGE_MODELS },
    { name: "openai_responses", supports: ["stream", "sync", "background"] },
  ],
  usageSchema: {
    seconds: SECONDS_FIELD,
    image_count: IMAGE_COUNT_FIELD,
    calls: PROMPT_CALL_FIELD,
  },
  usageProfiles: [
    {
      models: ["Berry1.0", "Berry1.0_Turbo", "Strawberry1.0", "Blueberry1.1", "Berry0.5_i2v_preview"],
      schema: { seconds: SECONDS_FIELD, resolution: resolutionField(["480p", "720p", "1080p"]) },
      examples: [
        { label: "480p · 5s", facts: { seconds: 5, resolution: "480p" } },
        { label: "720p · 5s", facts: { seconds: 5, resolution: "720p" } },
        { label: "1080p · 5s", facts: { seconds: 5, resolution: "1080p" } },
      ],
    },
    {
      models: ["Berry1.0_SD", "Berry1.0_SD_Turbo", "Strawberry1.0_SD"],
      schema: { seconds: SECONDS_FIELD, resolution: resolutionField(["720p", "1080p", "2k", "4k"]) },
      examples: [
        { label: "720p · 5s", facts: { seconds: 5, resolution: "720p" } },
        { label: "1080p · 5s", facts: { seconds: 5, resolution: "1080p" } },
        { label: "2k · 5s", facts: { seconds: 5, resolution: "2k" } },
        { label: "4k · 5s", facts: { seconds: 5, resolution: "4k" } },
      ],
    },
    {
      models: ["Berry1.0_HD", "Berry1.0_HD_Turbo", "Strawberry1.0_HD"],
      schema: { seconds: SECONDS_FIELD, resolution: resolutionField(["1080p", "2k", "4k"]) },
      examples: [
        { label: "1080p · 5s", facts: { seconds: 5, resolution: "1080p" } },
        { label: "2k · 5s", facts: { seconds: 5, resolution: "2k" } },
        { label: "4k · 5s", facts: { seconds: 5, resolution: "4k" } },
      ],
    },
    {
      models: ["Berry1.0_FHD", "Berry1.0_FHD_Turbo", "Strawberry1.0_FHD"],
      schema: { seconds: SECONDS_FIELD, resolution: resolutionField(["2k", "4k"]) },
      examples: [
        { label: "2k · 5s", facts: { seconds: 5, resolution: "2k" } },
        { label: "4k · 5s", facts: { seconds: 5, resolution: "4k" } },
      ],
    },
    {
      models: ["Strawberry1.0_Turbo"],
      schema: {
        seconds: SECONDS_FIELD,
        input_seconds: INPUT_VIDEO_SECONDS_FIELD,
        resolution: resolutionField(["480p", "720p", "1080p"]),
      },
      examples: [
        { label: "480p · 5s (3s ref)", facts: { seconds: 5, input_seconds: 3, resolution: "480p" } },
        { label: "720p · 5s (3s ref)", facts: { seconds: 5, input_seconds: 3, resolution: "720p" } },
        { label: "1080p · 5s (3s ref)", facts: { seconds: 5, input_seconds: 3, resolution: "1080p" } },
      ],
    },
    {
      models: ["Strawberry1.0_SD_Turbo"],
      schema: {
        seconds: SECONDS_FIELD,
        input_seconds: INPUT_VIDEO_SECONDS_FIELD,
        resolution: resolutionField(["720p", "1080p", "2k", "4k"]),
      },
      examples: [
        { label: "720p · 5s (3s ref)", facts: { seconds: 5, input_seconds: 3, resolution: "720p" } },
        { label: "1080p · 5s (3s ref)", facts: { seconds: 5, input_seconds: 3, resolution: "1080p" } },
        { label: "2k · 5s (3s ref)", facts: { seconds: 5, input_seconds: 3, resolution: "2k" } },
        { label: "4k · 5s (3s ref)", facts: { seconds: 5, input_seconds: 3, resolution: "4k" } },
      ],
    },
    {
      models: ["Strawberry1.0_HD_Turbo"],
      schema: {
        seconds: SECONDS_FIELD,
        input_seconds: INPUT_VIDEO_SECONDS_FIELD,
        resolution: resolutionField(["1080p", "2k", "4k"]),
      },
      examples: [
        { label: "1080p · 5s (3s ref)", facts: { seconds: 5, input_seconds: 3, resolution: "1080p" } },
        { label: "2k · 5s (3s ref)", facts: { seconds: 5, input_seconds: 3, resolution: "2k" } },
        { label: "4k · 5s (3s ref)", facts: { seconds: 5, input_seconds: 3, resolution: "4k" } },
      ],
    },
    {
      models: ["Strawberry1.0_FHD_Turbo"],
      schema: {
        seconds: SECONDS_FIELD,
        input_seconds: INPUT_VIDEO_SECONDS_FIELD,
        resolution: resolutionField(["2k", "4k"]),
      },
      examples: [
        { label: "2k · 5s (3s ref)", facts: { seconds: 5, input_seconds: 3, resolution: "2k" } },
        { label: "4k · 5s (3s ref)", facts: { seconds: 5, input_seconds: 3, resolution: "4k" } },
      ],
    },
    {
      models: ["Berry0.2_i2v_pro", "Berry0.2_i2v_lora", "W_animate"],
      schema: { seconds: SECONDS_FIELD, resolution: resolutionField(["480p", "720p"]) },
      examples: [
        { label: "480p · 5s", facts: { seconds: 5, resolution: "480p" } },
        { label: "720p · 5s", facts: { seconds: 5, resolution: "720p" } },
      ],
    },
    {
      models: ["Berry0.7_i2v_pro", "Berry0.7_i2v", "Berry0.7", "Berry0.7_videoedit"],
      schema: { seconds: SECONDS_FIELD, resolution: resolutionField(["720p", "1080p"]) },
      examples: [
        { label: "720p · 5s", facts: { seconds: 5, resolution: "720p" } },
        { label: "1080p · 5s", facts: { seconds: 5, resolution: "1080p" } },
      ],
    },
    {
      models: ["Berry0.6_i2v_flash"],
      schema: {
        seconds: SECONDS_FIELD,
        resolution: resolutionField(["720p", "1080p"]),
        audio: {
          type: "boolean",
          description: { en: "Audio generation", zh: "音频生成" },
        },
      },
      examples: [
        { label: "720p · audio · 5s", facts: { seconds: 5, resolution: "720p", audio: true } },
        { label: "720p · silent · 5s", facts: { seconds: 5, resolution: "720p", audio: false } },
        { label: "1080p · audio · 5s", facts: { seconds: 5, resolution: "1080p", audio: true } },
        { label: "1080p · silent · 5s", facts: { seconds: 5, resolution: "1080p", audio: false } },
      ],
    },
    {
      models: ["flashvsr"],
      schema: { seconds: VSR_SECONDS_FIELD, resolution: resolutionField(["720p", "1080p", "2k", "4k"]) },
      examples: [
        { label: "720p · 10s", facts: { seconds: 10, resolution: "720p" } },
        { label: "1080p · 10s", facts: { seconds: 10, resolution: "1080p" } },
        { label: "2k · 10s", facts: { seconds: 10, resolution: "2k" } },
        { label: "4k · 10s", facts: { seconds: 10, resolution: "4k" } },
      ],
    },
    {
      models: [
        "Zimage2.0_pro",
        "Zimage1.0_pro",
        "Faces_swap",
        "Head_swap",
        "Quenepa-Image-2.1-pro",
        "Quenepa-Image-2.1-turbo",
      ],
      schema: { image_count: IMAGE_COUNT_FIELD },
      examples: [{ label: "1 image", facts: { image_count: 1 } }],
    },
    {
      models: ["Quenepa_image_edit_pro", "Quenepa_image_edit2.1_pro"],
      schema: { image_count: IMAGE_COUNT_FIELD, input_images: INPUT_IMAGES_BAND_FIELD },
      examples: [
        { label: "1 image (1 input)", facts: { image_count: 1, input_images: "1" } },
        { label: "1 image (2 inputs)", facts: { image_count: 1, input_images: "2" } },
        { label: "1 image (3 inputs)", facts: { image_count: 1, input_images: "3" } },
      ],
    },
    {
      models: ["Quenepa_image_3.0"],
      schema: { image_count: IMAGE_COUNT_FIELD, input_images: INPUT_IMAGES_COUNT_FIELD },
      examples: [
        { label: "1 image (text-to-image)", facts: { image_count: 1, input_images: 0 } },
        { label: "1 image (1 input)", facts: { image_count: 1, input_images: 1 } },
      ],
    },
    {
      models: ["Quenepa_image_3.0_pro"],
      schema: {
        image_count: IMAGE_COUNT_FIELD,
        input_images: INPUT_IMAGES_COUNT_FIELD,
        resolution: resolutionField(["1k", "2k"], IMAGE_RESOLUTION_DESCRIPTION),
      },
      examples: [
        { label: "1k · 1 output (1 input)", facts: { image_count: 1, input_images: 1, resolution: "1k" } },
        { label: "2k · 1 output (1 input)", facts: { image_count: 1, input_images: 1, resolution: "2k" } },
      ],
    },
    {
      models: PROMPT_MODELS,
      schema: { calls: PROMPT_CALL_FIELD },
      examples: [{ label: "1 call", facts: { calls: 1 } }],
    },
  ],
  // Own-prefix /miorouter avoids Gin radix conflicts with mulerouter's /vendors/:vendor/v1/:model/generation.
  routes: [
    { method: "POST", path: "/miorouter/vendors/mtree/:model/v1/generation", type: "submit", decode: "createTask", render: "taskCreated" },
    { method: "GET", path: "/miorouter/vendors/mtree/:model/v1/generation/:task_id", type: "query", render: "taskStatus" },
  ],
};

function trimmed(value) {
  return String(value || "").trim();
}

function plainObject(value) {
  return value && typeof value === "object" && !Array.isArray(value) ? value : {};
}

function hasOwn(obj, key) {
  return Object.prototype.hasOwnProperty.call(obj, key);
}

function isFileRef(value) {
  return Boolean(value && typeof value === "object" && !Array.isArray(value) && trimmed(value.__fileRef));
}

function isNonEmptyMedia(value) {
  return isFileRef(value) || (typeof value === "string" && trimmed(value) !== "");
}

function mediaValue(value, fieldName) {
  if (isFileRef(value)) return value;
  if (typeof value === "string" && trimmed(value) !== "") return trimmed(value);
  throw new Error(fieldName + " must be a non-empty string");
}

function httpURLValue(value, fieldName) {
  if (typeof value !== "string" || !/^https?:\/\/\S+$/i.test(trimmed(value))) {
    throw new Error(fieldName + " must be an HTTP/HTTPS URL");
  }
  return trimmed(value);
}

function canonicalModelName(name) {
  const cleaned = trimmed(name).replace(/^mtree\//i, "");
  return MODEL_BY_FOLD[cleaned.toLowerCase()] || cleaned;
}

function specFor(model) {
  const canonical = canonicalModelName(model);
  return VIDEO_MODEL_SPECS[canonical] || IMAGE_MODEL_SPECS[canonical] || PROMPT_MODEL_SPECS[canonical] || null;
}

function wireModelName(model) {
  const canonical = canonicalModelName(model);
  const spec = specFor(canonical);
  return (spec && spec.wireName) || canonical;
}

function upstreamModel(ctx) {
  return canonicalModelName(
    trimmed(ctx && ctx.upstreamModel) || trimmed(ctx && ctx.model) || trimmed(plainObject(ctx && ctx.requestBody).model)
  );
}

function modelIsVideo(model) {
  return Boolean(VIDEO_MODEL_SPECS[canonicalModelName(model)]);
}

function modelIsImage(model) {
  return Boolean(IMAGE_MODEL_SPECS[canonicalModelName(model)]);
}

function modelIsPrompt(model) {
  return Boolean(PROMPT_MODEL_SPECS[canonicalModelName(model)]);
}

function apiRoot(ctx) {
  const base = trimmed((ctx && ctx.baseUrl) || meta.baseUrl).replace(/\/+$/, "");
  if (ctx && ctx.upstream && ctx.upstream.kind === "new_api") return base + "/miorouter";
  return base;
}

function submitHeaders(ctx) {
  return {
    Authorization: "Bearer " + trimmed(ctx && ctx.apiKey),
    "Content-Type": "application/json",
    Accept: "application/json",
  };
}

function queryHeaders(ctx) {
  return {
    Authorization: "Bearer " + trimmed(ctx && ctx.apiKey),
    Accept: "application/json",
  };
}

function parseIntStrict(value, fieldName) {
  const n = typeof value === "string" && value.trim() !== "" ? Number(value) : value;
  if (typeof n !== "number" || !Number.isInteger(n)) throw new Error(fieldName + " must be an integer");
  return n;
}

function parseOptionalSeed(req) {
  if (req.seed === undefined || req.seed === null) return undefined;
  const seed = parseIntStrict(req.seed, "seed");
  if (seed < -1 || seed > MAX_SEED) throw new Error("seed must be an integer between -1 and " + MAX_SEED);
  return seed;
}

function parseOptionalBoolean(value, fieldName, fallback) {
  if (value === undefined || value === null) return fallback;
  if (typeof value !== "boolean") throw new Error(fieldName + " must be a boolean");
  return value;
}

function reportedNumber(value) {
  const n = typeof value === "string" && trimmed(value) !== "" ? Number(value) : value;
  return typeof n === "number" && Number.isFinite(n) && n > 0 ? n : 0;
}

function parseVideoResolutionFromSize(size) {
  const raw = trimmed(size).toLowerCase();
  if (!raw) return "";
  if (["480p", "720p", "1080p", "2k", "4k"].includes(raw)) return raw;
  const parts = raw.replace("*", "x").split("x");
  if (parts.length !== 2) return "";
  const w = Number(parts[0]);
  const h = Number(parts[1]);
  if (!Number.isFinite(w) || !Number.isFinite(h) || w <= 0 || h <= 0) return "";
  const longSide = Math.max(w, h);
  if (longSide >= 3840) return "4k";
  if (longSide >= 2048) return "2k";
  if (longSide >= 1600) return "1080p";
  if (longSide >= 1000) return "720p";
  return "480p";
}

function parseImageResolutionFromSize(size) {
  const raw = trimmed(size).toLowerCase();
  if (!raw) return "";
  if (raw === "1k" || raw === "2k") return raw;
  const parts = raw.replace("*", "x").split("x");
  if (parts.length !== 2) return "";
  const w = Number(parts[0]);
  const h = Number(parts[1]);
  if (!Number.isFinite(w) || !Number.isFinite(h) || w <= 0 || h <= 0) return "";
  return Math.max(w, h) <= 1024 ? "1k" : "2k";
}

function normalizeResolution(rawValue, allowed, fallback) {
  const lower = trimmed(rawValue).toLowerCase();
  const mapped = parseVideoResolutionFromSize(lower) || lower;
  if (!mapped) {
    if (fallback) return fallback;
    throw new Error("resolution is required (" + allowed.join(", ") + ")");
  }
  if (!allowed.includes(mapped)) throw new Error("resolution must be one of: " + allowed.join(", "));
  return mapped;
}

function upstreamResolutionTag(res) {
  if (res === "2k" || res === "4k" || res === "1k") return res.toUpperCase();
  if (res.endsWith("p")) return res.slice(0, -1) + "P";
  return res;
}

function parseLoraList(value, fieldName) {
  if (value === undefined || value === null) return undefined;
  if (!Array.isArray(value)) throw new Error(fieldName + " must be an array");
  if (value.length > MAX_LORA_ITEMS) throw new Error(fieldName + " accepts at most " + MAX_LORA_ITEMS + " items");
  const out = [];
  for (let i = 0; i < value.length; i++) {
    const item = value[i];
    if (!item || typeof item !== "object" || Array.isArray(item)) throw new Error(fieldName + "[" + i + "] must be an object");
    const url = trimmed(item.url);
    if (!url) throw new Error(fieldName + "[" + i + "].url is required");
    const scale = item.scale === undefined || item.scale === null ? 1.0 : Number(item.scale);
    if (!Number.isFinite(scale) || scale < 0 || scale > 4) throw new Error(fieldName + "[" + i + "].scale must be between 0 and 4");
    out.push({ url: url, scale: scale });
  }
  return out;
}

function unwrapRequest(ctx) {
  const raw = plainObject(ctx && ctx.requestBody);
  const metadata = plainObject(raw.metadata);
  const input = plainObject(raw.input);
  const payload = plainObject(input.payload);
  return {
    raw: raw,
    merged: Object.assign({}, metadata, payload, raw),
    payload: payload,
  };
}

function firstImageCandidate(req) {
  if (isNonEmptyMedia(req.image)) return req.image;
  if (isNonEmptyMedia(req.input_reference)) return req.input_reference;
  if (Array.isArray(req.images) && req.images.length > 0 && isNonEmptyMedia(req.images[0])) return req.images[0];
  return undefined;
}

function collectInputImages(merged) {
  const out = [];
  const push = function (val, label) {
    if (!isNonEmptyMedia(val)) return;
    const resolved = mediaValue(val, label);
    out.push(resolved);
  };
  push(merged.image, "image");
  push(merged.input_reference, "input_reference");
  if (Array.isArray(merged.reference_images)) {
    for (let i = 0; i < merged.reference_images.length; i++) push(merged.reference_images[i], "reference_images[" + i + "]");
  }
  if (Array.isArray(merged.images)) {
    for (let i = 0; i < merged.images.length; i++) {
      if (i === 0 && (isNonEmptyMedia(merged.image) || isNonEmptyMedia(merged.input_reference))) {
        const candidate = merged.images[i];
        if (candidate === merged.image || candidate === merged.input_reference) continue;
      }
      push(merged.images[i], "images[" + i + "]");
    }
  }
  return out;
}

function parseDimension(value, fallback, minDim, maxDim, fieldName) {
  if (value === undefined || value === null || value === "") return fallback;
  const n = parseIntStrict(value, fieldName);
  if (n < minDim || n > maxDim) throw new Error(fieldName + " must be an integer between " + minDim + " and " + maxDim);
  return n;
}

function parseImageSize(size, spec) {
  const s = trimmed(size);
  if (!s) return { width: spec.defaultWidth, height: spec.defaultHeight };
  const parts = s.toLowerCase().replace("*", "x").split("x");
  if (parts.length !== 2) throw new Error("size must be WIDTHxHEIGHT");
  return {
    width: parseDimension(parts[0], spec.defaultWidth, spec.minDim || 256, spec.maxDim || 4096, "width"),
    height: parseDimension(parts[1], spec.defaultHeight, spec.minDim || 256, spec.maxDim || 4096, "height"),
  };
}

function applyCommonPayloadFields(payload, merged) {
  const seed = parseOptionalSeed(merged);
  if (seed !== undefined) payload.seed = seed;
  if (hasOwn(merged, "disable_content_moderation") && merged.disable_content_moderation !== undefined && merged.disable_content_moderation !== null) {
    payload.disable_content_moderation = parseOptionalBoolean(merged.disable_content_moderation, "disable_content_moderation", false);
  }
  if (hasOwn(merged, "negative_prompt") && merged.negative_prompt !== undefined && merged.negative_prompt !== null && trimmed(merged.negative_prompt) !== "") {
    payload.negative_prompt = String(merged.negative_prompt);
  }
  if (hasOwn(merged, "prompt_extend") && merged.prompt_extend !== undefined && merged.prompt_extend !== null) {
    payload.prompt_extend = parseOptionalBoolean(merged.prompt_extend, "prompt_extend", false);
  }
}

// MioRouter carries keyframes and reference material as typed media for
// Berry 1.0, Strawberry 1.0 and Blueberry.
function buildTypedVideoMedia(model, req) {
  if (req.media !== undefined && !Array.isArray(req.media)) throw new Error("media must be an array");
  const entries = (req.media || []).slice();
  const images = [...new Set([req.image, req.input_reference]
    .concat(Array.isArray(req.images) ? req.images : []).filter(isNonEmptyMedia))];
  const references = [
    ["reference_image", req.reference_images],
    ["reference_video", req.reference_videos ?? req.videos],
    ["reference_audio", req.reference_audios],
  ];
  for (const [type, sources] of references) {
    if (sources == null) continue;
    if (!Array.isArray(sources)) throw new Error(type + " inputs must be an array");
    for (const url of sources) entries.push({ type: type, url: url });
  }
  if (req.media && req.media.length && images.length) throw new Error("cannot mix media with input_reference or images");
  if (isNonEmptyMedia(req.first_frame) && images.length) throw new Error("provide the first frame only once");
  if (isNonEmptyMedia(req.last_frame) && images.length > 1) throw new Error("provide the last frame only once");
  if (entries.length || images.length > 2) {
    entries.unshift(...images.map((url) => ({ type: "reference_image", url: url })));
  } else {
    if (images.length) entries.push({ type: "first_frame", url: images[0] });
    if (images.length === 2) entries.push({ type: "last_frame", url: images[1] });
  }
  for (const type of ["first_frame", "last_frame"]) {
    if (isNonEmptyMedia(req[type])) entries.push({ type: type, url: req[type] });
  }
  const limits = {
    first_frame: 1, last_frame: 1, reference_image: 10, reference_video: 5, reference_audio: 5, file: 1, link: 1,
  };
  const counts = {};
  const media = entries.map(function (entry, index) {
    const field = "media[" + index + "]";
    if (!entry || typeof entry !== "object" || Array.isArray(entry)) throw new Error(field + " must be an object");
    const type = trimmed(entry.type);
    if (!hasOwn(limits, type)) throw new Error(field + ".type is unsupported");
    counts[type] = (counts[type] || 0) + 1;
    if (counts[type] > limits[type]) throw new Error("too many " + type + " media inputs");
    const image = type === "first_frame" || type === "last_frame" || type === "reference_image";
    const url = image ? mediaValue(entry.url, field + ".url") : httpURLValue(entry.url, field + ".url");
    return { type: type, url: url };
  });
  if (model === "Blueberry1.1" && (media.length !== 1 || !counts.first_frame)) {
    throw new Error(model + " requires exactly one first frame");
  }
  if (counts.last_frame && !counts.first_frame) throw new Error("last_frame requires first_frame");
  if (counts.first_frame && media.length > counts.first_frame + (counts.last_frame || 0)) {
    throw new Error("cannot mix keyframe fields (first_frame, last_frame) with reference fields");
  }
  if (counts.file && counts.link) throw new Error("file and link media cannot be combined");
  return media;
}

function buildVideoPayload(model, spec, merged, raw) {
  const payload = {};
  if (hasOwn(merged, "prompt") && merged.prompt !== null && merged.prompt !== undefined) {
    if (typeof merged.prompt !== "string") throw new Error("prompt must be a string");
    if (trimmed(merged.prompt)) payload.prompt = merged.prompt;
  }

  const resInput = merged.resolution !== undefined ? merged.resolution : merged.target_resolution !== undefined ? merged.target_resolution : raw.size || merged.size;
  const resolution = normalizeResolution(resInput, spec.resolutions, spec.kind === "flashvsr" ? "" : spec.defaultResolution);

  if (spec.kind === "flashvsr") {
    let rawVideo = merged.video;
    if (!isNonEmptyMedia(rawVideo) && Array.isArray(merged.videos) && merged.videos.length > 0) rawVideo = merged.videos[0];
    if (!trimmed(rawVideo)) throw new Error(model + " requires video");
    payload.video = httpURLValue(rawVideo, "video");
    payload.resolution = upstreamResolutionTag(resolution);
    applyCommonPayloadFields(payload, merged);
    return {
      payload: payload,
      action: "video_to_video",
      facts: { seconds: spec.maxDuration, resolution: resolution },
      hasReferenceVideos: false,
    };
  }

  if (spec.kind === "animate") {
    const rawImage = firstImageCandidate(merged);
    if (!isNonEmptyMedia(rawImage)) throw new Error(model + " requires image");
    let rawVideo = merged.video;
    if (!isNonEmptyMedia(rawVideo) && Array.isArray(merged.videos) && merged.videos.length > 0) rawVideo = merged.videos[0];
    if (!trimmed(rawVideo)) throw new Error(model + " requires video");
    const mode = trimmed(merged.mode).toLowerCase() || "animate";
    if (mode !== "animate" && mode !== "replace") throw new Error("mode must be animate or replace");
    payload.image = mediaValue(rawImage, "image");
    payload.video = httpURLValue(rawVideo, "video");
    payload.mode = mode;
    payload.resolution = upstreamResolutionTag(resolution);
    applyCommonPayloadFields(payload, merged);
    return {
      payload: payload,
      action: "video_to_video",
      facts: { seconds: spec.maxDuration, resolution: resolution },
      hasReferenceVideos: false,
    };
  }

  let hasReferenceVideos = false;
  if (spec.kind === "i2v_video" || spec.kind === "lora") {
    const rawImage = isNonEmptyMedia(merged.first_frame) ? merged.first_frame : firstImageCandidate(merged);
    const firstField = spec.firstField || "image";
    if (!isNonEmptyMedia(rawImage)) throw new Error(model + " requires " + firstField);
    if (!trimmed(payload.prompt)) throw new Error("prompt is required");
    payload[firstField] = mediaValue(rawImage, firstField);
    const last = isNonEmptyMedia(merged.last_frame) ? merged.last_frame : merged.last_image;
    if (isNonEmptyMedia(last)) {
      if (firstField === "first_frame") throw new Error(model + " does not accept a last frame");
      payload.last_image = mediaValue(last, "last_image");
    }
    if (spec.kind === "lora") {
      for (const field of ["loras", "high_noise_loras", "low_noise_loras"]) {
        const parsed = parseLoraList(merged[field], field);
        if (parsed !== undefined) payload[field] = parsed;
      }
    }
  } else {
    const media = buildTypedVideoMedia(model, merged);
    if (media.length > 0) payload.media = media;
    hasReferenceVideos = media.some((entry) => entry.type === "reference_video");
    if (!trimmed(payload.prompt) && media.length === 0) {
      throw new Error(model + " requires prompt or media");
    }
  }

  payload.resolution = upstreamResolutionTag(resolution);
  if (hasOwn(merged, "ratio") && trimmed(merged.ratio)) {
    const ratio = trimmed(merged.ratio).toLowerCase();
    if (!BERRY_RATIOS.includes(ratio)) throw new Error("ratio must be one of: " + BERRY_RATIOS.join(", "));
    payload.ratio = ratio;
  }

  const rawDuration = merged.duration !== undefined && merged.duration !== null ? merged.duration : merged.seconds;
  let duration = spec.defaultDuration;
  if (rawDuration !== undefined && rawDuration !== null) {
    duration = parseIntStrict(rawDuration, "duration");
    if (spec.allowsAutoDuration && duration === -1) {
      // Allowed; vendor chooses length up to maxDuration.
    } else if (duration < (spec.minDuration || 1) || duration > spec.maxDuration) {
      throw new Error("duration must be an integer from " + (spec.minDuration || 1) + " to " + spec.maxDuration);
    }
  }
  payload.duration = duration;

  let audioOn = true;
  if (hasOwn(merged, "audio")) {
    audioOn = parseOptionalBoolean(merged.audio, "audio", true);
    payload.audio = audioOn;
  } else if (spec.audioBilled) {
    payload.audio = true;
  }
  applyCommonPayloadFields(payload, merged);

  const outputDuration = Math.min(MAX_DURATION_SECONDS, duration === -1 ? spec.maxDuration : duration);
  let facts;
  if (spec.separateInputSeconds) {
    const inputReserve = hasReferenceVideos ? Math.min(MAX_DURATION_SECONDS, spec.referenceVideoMaxReserve || 15) : 0;
    facts = { seconds: outputDuration, input_seconds: inputReserve, resolution: resolution };
  } else {
    const billedDuration = Math.min(
      MAX_DURATION_SECONDS,
      outputDuration + (hasReferenceVideos ? spec.referenceVideoMaxReserve || 0 : 0)
    );
    facts = { seconds: billedDuration, resolution: resolution };
  }
  if (spec.audioBilled) {
    facts.audio = audioOn;
  }

  const hasMediaRefs = Array.isArray(payload.media) && payload.media.some(function (m) {
    return m.type === "reference_image" || m.type === "reference_video" || m.type === "reference_audio";
  });
  const hasMediaFrames = Array.isArray(payload.media) && payload.media.some(function (m) {
    return m.type === "first_frame" || m.type === "last_frame";
  });
  const action = hasReferenceVideos || hasMediaRefs ? "reference_to_video" : hasMediaFrames || payload.first_frame || payload.image ? "image_to_video" : "text_to_video";
  return { payload: payload, action: action, facts: facts, hasReferenceVideos: hasReferenceVideos };
}

function buildImagePayload(model, spec, merged, raw) {
  const payload = {};
  const n = merged.n === undefined || merged.n === null ? 1 : parseIntStrict(merged.n, "n");
  if (n < 1 || n > MAX_IMAGE_N) throw new Error("n must be an integer between 1 and " + MAX_IMAGE_N);
  // OpenAI /v1/images/generations clients routinely send n=1, while MioRouter
  // single-image endpoints reject input.payload.n; only forward when n > 1.
  if (n > 1) payload.n = n;

  if (spec.kind === "swap") {
    const rawImage = firstImageCandidate(merged);
    if (!isNonEmptyMedia(rawImage)) throw new Error(model + " requires image");
    let rawSecond = merged[spec.secondField];
    if (!isNonEmptyMedia(rawSecond) && Array.isArray(merged.images) && merged.images.length > 1 && merged.images[0] === rawImage) {
      rawSecond = merged.images[1];
    } else if (!isNonEmptyMedia(rawSecond) && Array.isArray(merged.reference_images) && merged.reference_images.length > 0) {
      rawSecond = merged.reference_images[0];
    }
    if (!isNonEmptyMedia(rawSecond)) throw new Error(model + " requires " + spec.secondField);
    payload.image = mediaValue(rawImage, "image");
    payload[spec.secondField] = mediaValue(rawSecond, spec.secondField);
    applyCommonPayloadFields(payload, merged);
    return { payload: payload, action: "image_to_image", facts: { image_count: n } };
  }

  if (spec.kind === "edit_band") {
    const prompt = typeof merged.prompt === "string" ? merged.prompt : "";
    if (!trimmed(prompt)) throw new Error("prompt is required");
    const inputs = collectInputImages(merged);
    if (inputs.length === 0) throw new Error(model + " requires image");
    if (inputs.length > spec.maxInputImages) throw new Error(model + " accepts at most " + spec.maxInputImages + " input images");
    payload.image = inputs[0];
    if (inputs.length > 1) payload.reference_images = inputs.slice(1);
    payload.prompt = prompt;
    applyCommonPayloadFields(payload, merged);
    return {
      payload: payload,
      action: "image_to_image",
      facts: { image_count: n, input_images: String(inputs.length) },
    };
  }

  if (spec.kind === "image_3") {
    const prompt = typeof merged.prompt === "string" ? merged.prompt : "";
    const inputs = collectInputImages(merged);
    if (!trimmed(prompt) && inputs.length === 0) throw new Error(model + " requires prompt or input images");
    if (inputs.length > MAX_IMAGE_N) throw new Error("input images cannot exceed " + MAX_IMAGE_N);
    if (trimmed(prompt)) payload.prompt = prompt;
    if (inputs.length === 1) payload.image = inputs[0];
    else if (inputs.length > 1) {
      payload.image = inputs[0];
      payload.reference_images = inputs.slice(1);
    }
    const rawSize = raw.size || merged.size;
    let resInput = merged.resolution !== undefined ? merged.resolution : rawSize;
    if ((resInput === undefined || resInput === null || trimmed(resInput) === "") && (merged.width !== undefined || merged.height !== undefined)) {
      const w = parseDimension(merged.width, 1024, 256, 4096, "width");
      const h = parseDimension(merged.height, 1024, 256, 4096, "height");
      resInput = w + "x" + h;
    }
    const mappedRes = parseImageResolutionFromSize(resInput);
    if (resInput !== undefined && resInput !== null && trimmed(resInput) !== "" && !mappedRes) {
      throw new Error("resolution must be 1k or 2k");
    }
    // Quenepa_image_3.0 / 3.0_pro do not accept input.payload.resolution upstream;
    // 1k/2k is a billing tier derived from size/dimensions, while size/width/height
    // are forwarded when explicitly supplied.
    if (rawSize !== undefined && rawSize !== null && trimmed(rawSize) !== "") {
      const s = trimmed(rawSize);
      if (s.toLowerCase() !== "1k" && s.toLowerCase() !== "2k") {
        payload.size = s;
      }
    }
    if (merged.width !== undefined && merged.width !== null && merged.width !== "") {
      payload.width = parseDimension(merged.width, 1024, 256, 4096, "width");
    }
    if (merged.height !== undefined && merged.height !== null && merged.height !== "") {
      payload.height = parseDimension(merged.height, 1024, 256, 4096, "height");
    }
    const res = mappedRes || spec.defaultResolution;
    applyCommonPayloadFields(payload, merged);
    const facts = { image_count: n, input_images: inputs.length };
    if (spec.resolutionBilled) facts.resolution = res;
    return {
      payload: payload,
      action: inputs.length > 0 ? "image_to_image" : "text_to_image",
      facts: facts,
    };
  }

  // Flat per-image text-to-image model.
  const prompt = typeof merged.prompt === "string" ? merged.prompt : "";
  if (!trimmed(prompt)) throw new Error("prompt is required");
  payload.prompt = prompt;
  if (raw.size || merged.size || merged.width !== undefined || merged.height !== undefined) {
    const dims = raw.size || merged.size ? parseImageSize(raw.size || merged.size, spec) : { width: spec.defaultWidth || 1024, height: spec.defaultHeight || 1024 };
    payload.width = merged.width !== undefined && merged.width !== null ? parseDimension(merged.width, dims.width, spec.minDim || 256, spec.maxDim || 4096, "width") : dims.width;
    payload.height = merged.height !== undefined && merged.height !== null ? parseDimension(merged.height, dims.height, spec.minDim || 256, spec.maxDim || 4096, "height") : dims.height;
  }
  applyCommonPayloadFields(payload, merged);
  return { payload: payload, action: "text_to_image", facts: { image_count: n } };
}

function buildPromptPayload(merged) {
  const text =
    typeof merged.text === "string" && trimmed(merged.text)
      ? merged.text
      : typeof merged.prompt === "string"
        ? merged.prompt
        : "";
  if (!trimmed(text)) throw new Error("text or prompt is required");
  const payload = { text: text };
  const rawImage = firstImageCandidate(merged);
  if (isNonEmptyMedia(rawImage)) {
    payload.image = mediaValue(rawImage, "image");
  }
  applyCommonPayloadFields(payload, merged);
  return { payload: payload, action: "prompt_optimization", facts: { calls: 1 } };
}

function convertTaskRequest(ctx) {
  const model = upstreamModel(ctx);
  if (!model) throw new Error("model is required");
  const spec = specFor(model);
  if (!spec) throw new Error("unsupported model: " + model);

  const { raw, merged } = unwrapRequest(ctx);
  let built;
  if (modelIsVideo(model)) built = buildVideoPayload(model, spec, merged, raw);
  else if (modelIsImage(model)) built = buildImagePayload(model, spec, merged, raw);
  else built = buildPromptPayload(merged);

  const wire = wireModelName(model);
  return {
    canonicalModel: model,
    wireModel: wire,
    body: {
      model: "mtree/" + wire,
      input: {
        payload: built.payload,
      },
    },
    action: built.action,
    facts: built.facts,
    hasReferenceVideos: Boolean(built.hasReferenceVideos),
  };
}

function formatMioError(body, fallback) {
  const obj = plainObject(body);
  if (typeof body === "string" && trimmed(body)) return trimmed(body);
  const output = plainObject(obj.output);
  const errObj = plainObject(obj.error);
  const msg = trimmed(errObj.message || errObj.detail || output.error_message || output.message || obj.message);
  const code = obj.code !== undefined && obj.code !== null && String(obj.code) !== "200" ? String(obj.code) : trimmed(errObj.code);
  if (code && msg) return "[" + code + "] " + msg;
  return msg || fallback;
}

function extractMediaValue(item) {
  if (typeof item === "string") return trimmed(item);
  if (!item || typeof item !== "object") return "";
  const direct = trimmed(
    item.url ||
    item.image_url ||
    item.img_url ||
    item.image ||
    item.video_url ||
    item.video ||
    item.b64_json ||
    item.b64_image
  );
  if (direct) return direct;
  if (item.image_url && typeof item.image_url === "object") {
    return trimmed(item.image_url.url);
  }
  if (item.video_url && typeof item.video_url === "object") {
    return trimmed(item.video_url.url);
  }
  return "";
}

function firstStringArray(value) {
  const out = [];
  if (typeof value === "string") {
    if (trimmed(value)) out.push(trimmed(value));
    return out;
  }
  if (Array.isArray(value)) {
    for (const item of value) {
      const s = extractMediaValue(item);
      if (s) out.push(s);
    }
    return out;
  }
  if (value && typeof value === "object") {
    const direct = extractMediaValue(value);
    if (direct) {
      out.push(direct);
      return out;
    }
    for (const nested of [
      value.image_urls,
      value.image_url,
      value.images,
      value.video_urls,
      value.video_url,
      value.videos,
      value.results,
      value.data,
      value.urls,
    ]) {
      if (nested !== undefined && nested !== null) {
        const sub = firstStringArray(nested);
        if (sub.length) return sub;
      }
    }
  }
  return out;
}

function extractChoicesImages(choices) {
  const out = [];
  if (!Array.isArray(choices)) return out;
  for (const choice of choices) {
    const content = choice && choice.message && choice.message.content;
    if (!Array.isArray(content)) continue;
    for (const part of content) {
      const s = extractMediaValue(part);
      if (s) out.push(s);
    }
  }
  return out;
}

function extractVideos(body) {
  const obj = plainObject(body);
  const output = plainObject(obj.output);
  for (const cand of [
    output.video_url,
    output.video_urls,
    output.videos,
    output.video,
    output.results,
    output.result,
    output.data,
    output.media_url,
    output.media_urls,
    output.output_url,
    output.output_urls,
    output.urls,
    output.url,
    obj.videos,
    obj.video_url,
    obj.video_urls,
    obj.data,
    obj.results,
    obj.result,
  ]) {
    const urls = firstStringArray(cand);
    if (urls.length) return urls;
  }
  return [];
}

function extractImages(body) {
  const obj = plainObject(body);
  const output = plainObject(obj.output);
  for (const cand of [
    output.image_url,
    output.image_urls,
    output.images,
    output.image,
    output.results,
    output.result,
    output.data,
    output.artifacts,
    output.media_url,
    output.media_urls,
    output.output_url,
    output.output_urls,
    output.urls,
    output.url,
    obj.image_url,
    obj.image_urls,
    obj.images,
    obj.results,
    obj.result,
    obj.data,
    obj.urls,
    obj.url,
  ]) {
    const urls = firstStringArray(cand);
    if (urls.length) return urls;
  }
  const fromChoices = extractChoicesImages(output.choices || obj.choices);
  if (fromChoices.length) return fromChoices;
  return [];
}

function extractPromptText(body) {
  const obj = plainObject(body);
  const output = plainObject(obj.output);
  for (const cand of [output.text, output.prompt, output.result, output.content, obj.text, obj.result]) {
    if (typeof cand === "string" && trimmed(cand)) return cand;
  }
  return "";
}

export function buildSubmitRequest(ctx) {
  const converted = convertTaskRequest(ctx);
  return {
    url: apiRoot(ctx) + "/vendors/mtree/" + converted.wireModel + "/v1/generation",
    method: "POST",
    headers: submitHeaders(ctx),
    body: converted.body,
    action: converted.action,
  };
}

export function parseSubmitResponse(ctx, resp) {
  const body = plainObject(resp && resp.body);
  const output = plainObject(body.output);
  if (resp && resp.status >= 400) {
    throw new Error(formatMioError(body, "upstream HTTP " + resp.status));
  }
  if (body.code !== undefined && body.code !== null && String(body.code) !== "200") {
    throw new Error(formatMioError(body, "submission rejected"));
  }
  if (body.error) {
    throw new Error(formatMioError(body, "submission rejected"));
  }
  const status = trimmed(output.task_status || body.status).toUpperCase();
  if (status === "FAILED" || status === "CANCELED" || status === "CANCELLED") {
    throw new Error(formatMioError(body, "submission rejected"));
  }
  const taskId = trimmed(output.task_id || body.task_id || body.id);
  if (!taskId) throw new Error("output.task_id is missing in submit response");

  let state = null;
  if (ctx && ctx.requestBody) {
    const converted = convertTaskRequest(ctx);
    state = {
      facts: converted.facts,
      hasReferenceVideos: converted.hasReferenceVideos,
    };
  }
  const out = { taskId: taskId, taskData: body, state: state };
  if (status === "SUCCEEDED" || status === "COMPLETED") {
    const immediate = parseTaskResult(ctx, body);
    if (immediate.status === "SUCCESS") out.immediate = immediate;
  }
  return out;
}

export function extractUsage(ctx) {
  return convertTaskRequest(ctx).facts;
}

export function extractUsageOnComplete(task, _taskResult, body) {
  const model = upstreamModel(task);
  const spec = specFor(model);
  if (!spec) return {};

  const rawState = plainObject(task && task.state);
  const stateFacts = plainObject(rawState.facts || rawState);
  const obj = plainObject(body);
  const usage = plainObject(obj.usage);
  const output = plainObject(obj.output);

  if (modelIsPrompt(model)) {
    return { calls: 1 };
  }

  if (modelIsImage(model)) {
    const reservedCount = reportedNumber(stateFacts.image_count) || 1;
    let outCount = reportedNumber(usage.output_image_count !== undefined ? usage.output_image_count : usage.image_count);
    if (!Number.isInteger(outCount) || outCount < 1 || outCount > MAX_IMAGE_N) {
      outCount = extractImages(obj).length;
    }
    if (outCount < 1 || outCount > MAX_IMAGE_N) outCount = reservedCount;

    const settled = Object.assign({}, stateFacts, { image_count: Math.min(outCount, MAX_IMAGE_N) });
    if (spec.kind === "image_3") {
      if (hasOwn(usage, "input_image_count") || hasOwn(usage, "input_images")) {
        const rawIn = usage.input_image_count !== undefined ? usage.input_image_count : usage.input_images;
        if (typeof rawIn === "number" && Number.isInteger(rawIn) && rawIn >= 0 && rawIn <= MAX_IMAGE_N) {
          settled.input_images = rawIn;
        }
      }
      if (spec.resolutionBilled && trimmed(usage.resolution)) {
        const res = parseImageResolutionFromSize(usage.resolution);
        if (res) settled.resolution = res;
      }
    }
    return settled;
  }

  if (spec.separateInputSeconds) {
    const reservedOut = Math.min(MAX_DURATION_SECONDS, reportedNumber(stateFacts.seconds) || spec.maxDuration || 30);
    const reservedIn = Math.min(MAX_DURATION_SECONDS, reportedNumber(stateFacts.input_seconds));
    let reportedIn = reportedNumber(
      usage.input_video_duration !== undefined ? usage.input_video_duration : usage.input_seconds
    );
    let reportedOut = reportedNumber(
      usage.output_video_duration !== undefined
        ? usage.output_video_duration
        : usage.output_seconds !== undefined
          ? usage.output_seconds
          : output.duration !== undefined
            ? output.duration
            : obj.duration
    );
    const reportedTotal = reportedNumber(usage.total_duration !== undefined ? usage.total_duration : usage.total_seconds);
    if (reportedOut <= 0 && reportedTotal > 0) {
      reportedOut = reportedIn > 0 && reportedTotal > reportedIn ? reportedTotal - reportedIn : reportedTotal;
    }
    if (reportedOut <= 0) {
      reportedOut = reportedNumber(usage.duration !== undefined ? usage.duration : usage.seconds);
    }
    if (reportedOut <= 0 || reportedOut > MAX_DURATION_SECONDS) return {};
    const settledIn =
      reservedIn > 0
        ? reportedIn > 0 && reportedIn <= MAX_DURATION_SECONDS
          ? Math.min(reportedIn, reservedIn)
          : reservedIn
        : 0;
    const settled = Object.assign({}, stateFacts, {
      seconds: Math.min(reportedOut, reservedOut),
      input_seconds: settledIn,
    });
    if (trimmed(usage.resolution)) {
      const res = parseVideoResolutionFromSize(usage.resolution);
      if (res && Array.isArray(spec.resolutions) && spec.resolutions.includes(res)) {
        settled.resolution = res;
      }
    }
    return settled;
  }

  // Video settlement: prefer total_duration, then duration; never sum duration + input_video_duration.
  const hasReferenceVideos = rawState.hasReferenceVideos === true;
  const fallbackCap = Math.min(MAX_DURATION_SECONDS, (spec.maxDuration || 30) + (spec.referenceVideoMaxReserve || 0));
  const reservedSeconds = Math.min(MAX_DURATION_SECONDS, reportedNumber(stateFacts.seconds) || fallbackCap);

  let reportedSeconds = reportedNumber(usage.total_duration !== undefined ? usage.total_duration : usage.total_seconds);
  if (reportedSeconds <= 0) {
    reportedSeconds = reportedNumber(usage.duration !== undefined ? usage.duration : usage.seconds);
  }
  if (reportedSeconds <= 0 && !hasReferenceVideos) {
    reportedSeconds = reportedNumber(
      usage.output_video_duration !== undefined
        ? usage.output_video_duration
        : usage.output_seconds !== undefined
          ? usage.output_seconds
          : output.duration !== undefined
            ? output.duration
            : obj.duration
    );
  }
  if (reportedSeconds <= 0 || reportedSeconds > MAX_DURATION_SECONDS) return {};

  const settled = Object.assign({}, stateFacts, { seconds: Math.min(reportedSeconds, reservedSeconds) });
  if (trimmed(usage.resolution)) {
    const res = parseVideoResolutionFromSize(usage.resolution);
    if (res && Array.isArray(spec.resolutions) && spec.resolutions.includes(res)) {
      settled.resolution = res;
    }
  }
  return settled;
}

export function buildQueryRequest(ctx) {
  const model = upstreamModel(ctx);
  if (!specFor(model)) throw new Error("unsupported model: " + model);
  return {
    url: apiRoot(ctx) + "/vendors/mtree/" + wireModelName(model) + "/v1/generation/" + encodeURIComponent(trimmed(ctx.taskId)),
    method: "GET",
    headers: queryHeaders(ctx),
  };
}

export function parseTaskResult(ctx, body) {
  const obj = plainObject(body);
  const output = plainObject(obj.output);
  if (obj.code !== undefined && obj.code !== null && String(obj.code) !== "200") {
    return { status: "FAILURE", reason: formatMioError(obj, "task failed") };
  }
  const status = trimmed(output.task_status || obj.status).toUpperCase();

  if (status === "PENDING" || status === "QUEUED") return { status: "SUBMITTED" };
  if (status === "RUNNING" || status === "PROCESSING") return { status: "IN_PROGRESS" };
  if (status === "SUCCEEDED" || status === "COMPLETED") {
    const model = upstreamModel(ctx);
    if (modelIsPrompt(model)) {
      return { status: "SUCCESS", progress: "100%" };
    }
    const urls = modelIsImage(model) ? extractImages(obj) : extractVideos(obj);
    if (!urls.length) {
      const fallback = modelIsImage(model) ? extractVideos(obj) : extractImages(obj);
      if (!fallback.length) return { status: "FAILURE", reason: "task completed without media output" };
      return { status: "SUCCESS", url: fallback[0], progress: "100%" };
    }
    return { status: "SUCCESS", url: urls[0], progress: "100%" };
  }
  if (status === "FAILED" || status === "CANCELED" || status === "CANCELLED") {
    return { status: "FAILURE", reason: formatMioError(obj, "task failed") };
  }
  if (obj.error) {
    return { status: "FAILURE", reason: formatMioError(obj, "task failed") };
  }
  return { status: "UNKNOWN", reason: "unrecognized status: " + status };
}

export function listArtifacts(task) {
  if (!task || task.status !== "SUCCESS") return [];
  const data = plainObject(task.data);
  const model = upstreamModel(task);
  if (modelIsPrompt(model)) return [];
  if (modelIsImage(model) || (!modelIsVideo(model) && extractImages(data).length > 0)) {
    return extractImages(data).map(function (_url, index) {
      return { key: "image-" + (index + 1), type: "image" };
    });
  }
  return extractVideos(data).length ? [{ key: "video", type: "video" }] : [];
}

export function buildContentRequest(ctx) {
  const data = plainObject(ctx && ctx.data);
  let url = "";
  if (ctx.artifactKey === "video") {
    url = extractVideos(data)[0] || "";
  } else if (String(ctx.artifactKey || "").startsWith("image-")) {
    const images = extractImages(data);
    const idx = Number(String(ctx.artifactKey).slice("image-".length)) - 1;
    if (Number.isInteger(idx) && idx >= 0 && idx < images.length) url = images[idx];
  }
  if (!url) throw new Error("artifact_not_found");
  return { url: url, method: (ctx.clientRequest && ctx.clientRequest.method) || "GET", credentialless: true };
}

function nativeRenderedStatus(task) {
  const data = plainObject(task && task.data);
  const output = Object.assign({}, plainObject(data.output), { task_id: task.task_id });
  const mappedStatus = {
    NOT_START: "PENDING",
    SUBMITTED: "PENDING",
    QUEUED: "PENDING",
    IN_PROGRESS: "RUNNING",
    SUCCESS: "SUCCEEDED",
    FAILURE: "FAILED",
  }[task.status];
  if (mappedStatus && (!output.task_status || task.status === "FAILURE")) {
    output.task_status = mappedStatus;
  }
  const out = Object.assign({}, data, { output: output });
  if (task.status === "FAILURE") {
    out.code = out.code && String(out.code) !== "200" ? out.code : "500";
    if (!out.message && task.fail_reason) out.message = task.fail_reason;
  }
  if (task.status === "SUCCESS") {
    if (output.video_url !== undefined) {
      const artifact = task.artifacts && task.artifacts.video;
      if (artifact && trimmed(artifact.url)) output.video_url = [trimmed(artifact.url)];
    }
    if (Array.isArray(output.image_url)) {
      const rewritten = [];
      for (let i = 0; i < output.image_url.length; i++) {
        const artifact = task.artifacts && task.artifacts["image-" + (i + 1)];
        rewritten.push(artifact && trimmed(artifact.url) ? trimmed(artifact.url) : output.image_url[i]);
      }
      output.image_url = rewritten;
    }
  }
  return out;
}

export const native = {
  createTask: function (ctx) {
    if (!ctx.body || ctx.body.kind !== "json" || !ctx.body.value || typeof ctx.body.value !== "object" || Array.isArray(ctx.body.value)) {
      throw new Error("JSON object required");
    }
    const req = ctx.body.value;
    const rawModel = trimmed((ctx.params && ctx.params.model) || req.model);
    if (!rawModel) throw new Error("model is required");
    const canonical = canonicalModelName(rawModel);
    return {
      kind: "submit",
      model: canonical,
      action: modelIsVideo(canonical) ? "generate_video" : modelIsImage(canonical) ? "generate_image" : "prompt_optimization",
      requestBody: Object.assign({}, req, { model: canonical }),
    };
  },
  taskCreated: function (_ctx, task) {
    return nativeRenderedStatus(task);
  },
  taskStatus: function (_ctx, task) {
    return nativeRenderedStatus(task);
  },
};

function imageDatum(image) {
  if (/^https?:\/\//i.test(image)) return { url: image };
  const match = /^data:[^;,]*;base64,(.*)$/s.exec(image);
  return { b64_json: match ? match[1] : image };
}

function responsesInput(req) {
  const texts = [],
    images = [],
    videos = [],
    audios = [];
  const input = req.input;
  if (typeof input === "string") texts.push(input);
  else if (Array.isArray(input)) {
    for (const item of input) {
      if (typeof item === "string") {
        texts.push(item);
        continue;
      }
      if (!item || typeof item !== "object" || Array.isArray(item)) continue;
      const content = item.content === undefined ? [item] : Array.isArray(item.content) ? item.content : [item.content];
      for (const part of content) {
        if (typeof part === "string") {
          texts.push(part);
          continue;
        }
        if (!part || typeof part !== "object" || Array.isArray(part)) continue;
        if (["input_text", "text"].includes(part.type) && typeof part.text === "string") texts.push(part.text);
        if (["input_image", "image_url"].includes(part.type)) {
          let image = part.image_url;
          if (image && typeof image === "object") image = image.url;
          if (trimmed(image)) images.push(trimmed(image));
        }
        if (["input_video", "video_url"].includes(part.type)) {
          let video = part.video_url;
          if (video && typeof video === "object") video = video.url;
          if (trimmed(video)) videos.push(trimmed(video));
        }
        if (["input_audio", "audio_url"].includes(part.type)) {
          let audio = part.audio_url;
          if (audio && typeof audio === "object") audio = audio.url;
          if (trimmed(audio)) audios.push(trimmed(audio));
        }
      }
    }
  }
  return {
    prompt: texts
      .filter(function (text) {
        return trimmed(text);
      })
      .join("\n"),
    images: images,
    videos: videos,
    audios: audios,
  };
}

function responsesOutputText(ctx, task) {
  const model = upstreamModel(task) || upstreamModel(ctx);
  if (modelIsPrompt(model)) {
    const text = extractPromptText(plainObject(task && task.data));
    if (!text) throw new Error("prompt optimization output is unavailable");
    return text;
  }
  if (modelIsImage(model)) {
    const images = extractImages(plainObject(task && task.data));
    if (!images.length) throw new Error("image artifact is unavailable");
    return images
      .map(function (_url, index) {
        const artifact = ctx && ctx.artifacts && ctx.artifacts["image-" + (index + 1)];
        const url = trimmed(artifact && artifact.url);
        if (!url) throw new Error("image artifact is unavailable");
        return "![Image " + (index + 1) + "](<" + url + ">)";
      })
      .join("\n\n");
  }
  const artifact = ctx && ctx.artifacts && ctx.artifacts.video;
  const url = trimmed(artifact && artifact.url);
  if (!url) throw new Error("video artifact is unavailable");
  const escaped = url
    .replace(/&/g, "&amp;")
    .replace(/\u0022/g, "&quot;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");
  return '<video controls src="' + escaped + '"></video>';
}

function parseMultipartForm(ctx, filePolicy) {
  const fields = plainObject(ctx.body && ctx.body.fields);
  const req = {};
  for (const name of Object.keys(fields)) {
    const values = fields[name] || [];
    if (["images", "reference_images", "reference_videos", "reference_audios"].includes(name)) {
      req[name] = values;
    } else {
      if (values.length > 1) throw new Error(name + " must be provided once");
      req[name] = values[0];
    }
  }
  if (req.media !== undefined) {
    try {
      req.media = JSON.parse(req.media);
    } catch {
      throw new Error("media must be a JSON array");
    }
  }
  if (req.metadata !== undefined) {
    let parsed;
    try {
      parsed = JSON.parse(req.metadata);
    } catch (e) {
      throw new Error("metadata must be a JSON object string");
    }
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error("metadata must be a JSON object string");
    req.metadata = parsed;
  }
  for (const key of ["seconds", "duration", "seed", "n", "width", "height"]) {
    if (req[key] !== undefined && req[key] !== "") req[key] = Number(req[key]);
  }
  for (const key of ["audio", "prompt_extend", "disable_content_moderation"]) {
    if (req[key] === undefined) continue;
    if (req[key] !== "true" && req[key] !== "false") throw new Error(key + " must be true or false");
    req[key] = req[key] === "true";
  }
  filePolicy(req, (ctx.body && ctx.body.files) || []);
  return req;
}

const FORWARDED_FIELDS = [
  "size",
  "resolution",
  "target_resolution",
  "ratio",
  "duration",
  "seconds",
  "width",
  "height",
  "audio",
  "prompt_extend",
  "disable_content_moderation",
  "negative_prompt",
  "seed",
  "mode",
  "video",
  "media",
  "first_frame",
  "last_frame",
  "last_image",
  "face_image",
  "head_image",
  "reference_images",
  "reference_videos",
  "reference_audios",
  "loras",
  "high_noise_loras",
  "low_noise_loras",
  "metadata",
];

function uploadedImageRef(file) {
  const rawMime = trimmed(file.mimeType).toLowerCase();
  return {
    __fileRef: file.ref,
    encoding: "dataUrl",
    mimeType: /^image\/[a-z0-9.+-]+$/.test(rawMime) ? rawMime : "image/png",
    maxBytes: MAX_INPUT_IMAGE_BYTES,
  };
}

export const protocols = {
  openai_video: {
    decodeRequest: function (ctx) {
      let req;
      const uploadedImages = [];
      if (ctx.body && ctx.body.kind === "json") {
        req = ctx.body.value;
        if (!req || typeof req !== "object" || Array.isArray(req)) throw new Error("request body must be an object");
      } else if (ctx.body && ctx.body.kind === "multipart") {
        req = parseMultipartForm(ctx, function (target, files) {
          for (const file of files) {
            if (file.field === "video") throw new Error("video uploads must be passed as an HTTP/HTTPS URL");
            const upload = uploadedImageRef(file);
            if (file.field === "first_frame" && !target.first_frame) target.first_frame = upload;
            else if (file.field === "last_frame" && !target.last_frame) target.last_frame = upload;
            else if (file.field === "last_image" && !target.last_image) target.last_image = upload;
            else uploadedImages.push(upload);
          }
        });
      } else {
        throw new Error("JSON or multipart body required");
      }

      const canonical = canonicalModelName(ctx.model);
      const requestBody = { model: canonical };
      if (req.prompt !== undefined) requestBody.prompt = req.prompt;
      const images = [];
      for (const img of [].concat(
        isNonEmptyMedia(req.image) ? [req.image] : [],
        isNonEmptyMedia(req.input_reference) ? [req.input_reference] : [],
        Array.isArray(req.images) ? req.images : [],
        uploadedImages
      )) {
        if (isNonEmptyMedia(img)) images.push(img);
      }
      if (images.length === 1 && !req.image) requestBody.image = images[0];
      else if (images.length > 0) requestBody.images = images;

      for (const field of FORWARDED_FIELDS) {
        if (hasOwn(req, field)) requestBody[field] = req[field];
      }
      const hasMedia = images.length > 0 || isNonEmptyMedia(requestBody.first_frame) || isNonEmptyMedia(requestBody.video) || (Array.isArray(requestBody.media) && requestBody.media.length > 0);
      return {
        kind: "submit",
        model: canonical,
        action: hasMedia ? "image_to_video" : "text_to_video",
        requestBody: requestBody,
      };
    },
    render: function (_ctx, task) {
      const statuses = {
        NOT_START: "queued",
        SUBMITTED: "queued",
        QUEUED: "queued",
        IN_PROGRESS: "in_progress",
        SUCCESS: "completed",
        FAILURE: "failed",
      };
      const output = {
        id: task.task_id,
        object: "video",
        model: (task.properties && task.properties.origin_model_name) || "",
        status: statuses[task.status] || "unknown",
        progress: Number(String(task.progress || "0").replace("%", "")) || 0,
        created_at: Number(task.created_at || 0),
      };
      const completedAt = Number(task.finished_at || task.updated_at || 0);
      if (completedAt > 0) output.completed_at = completedAt;
      if (task.status === "FAILURE") {
        output.error = { code: "video_generation_failed", message: trimmed(task.fail_reason) || "video generation failed" };
      }
      return output;
    },
  },
  openai_image: {
    decodeRequest: function (ctx) {
      const model = canonicalModelName(ctx.model);
      if (!model) throw new Error("model is required");
      let req = {};
      const uploads = [];
      if (ctx.body && ctx.body.kind === "json") {
        req = ctx.body.value;
        if (!req || typeof req !== "object" || Array.isArray(req)) throw new Error("request body must be an object");
      } else if (ctx.body && ctx.body.kind === "multipart") {
        req = parseMultipartForm(ctx, function (target, files) {
          for (const file of files) {
            const upload = uploadedImageRef(file);
            if (file.field === "face_image" && !target.face_image) target.face_image = upload;
            else if (file.field === "head_image" && !target.head_image) target.head_image = upload;
            else if (file.field === "image" && !target.image) target.image = upload;
            else uploads.push(upload);
          }
        });
      } else {
        throw new Error("JSON or multipart body required");
      }

      if (req.stream !== undefined && req.stream !== false && req.stream !== "false") {
        throw new Error("stream is not supported on images endpoints");
      }
      if (req.response_format !== undefined && req.response_format !== "url" && req.response_format !== "b64_json") {
        throw new Error("response_format must be url or b64_json");
      }

      const requestBody = { model: model };
      if (req.n !== undefined && req.n !== null) requestBody.n = req.n;
      if (req.prompt !== undefined) requestBody.prompt = req.prompt;
      if (isNonEmptyMedia(req.image)) requestBody.image = req.image;
      const extraRefs = [];
      if (Array.isArray(req.reference_images)) {
        for (const item of req.reference_images) if (isNonEmptyMedia(item)) extraRefs.push(item);
      }
      if (Array.isArray(req.images)) {
        for (const item of req.images) {
          if (!isNonEmptyMedia(item)) continue;
          if (!requestBody.image) requestBody.image = item;
          else extraRefs.push(item);
        }
      }
      for (const upload of uploads) {
        if (!requestBody.image) requestBody.image = upload;
        else extraRefs.push(upload);
      }
      if (extraRefs.length) requestBody.reference_images = extraRefs;

      for (const field of ["size", "resolution", "width", "height", "seed", "disable_content_moderation", "negative_prompt", "face_image", "head_image", "metadata"]) {
        if (hasOwn(req, field)) requestBody[field] = req[field];
      }

      const isEdit = Boolean(requestBody.image || requestBody.face_image || requestBody.head_image || extraRefs.length);
      if (ctx.operation === "edit" && !isEdit) throw new Error("image is required");
      return {
        kind: "submit",
        model: model,
        action: isEdit ? "image_to_image" : "text_to_image",
        requestBody: requestBody,
      };
    },
    render: function (ctx, task) {
      const data = plainObject(task && task.data);
      const urls = extractImages(data);
      const out = [];
      for (let i = 0; i < urls.length; i++) {
        const artifact = ctx && ctx.artifacts && ctx.artifacts["image-" + (i + 1)];
        const resolved = trimmed(artifact && artifact.url) || urls[i];
        out.push(imageDatum(resolved));
      }
      return { created: Number(task.created_at || 0), data: out, metadata: data };
    },
  },
  openai_responses: {
    decodeRequest: function (ctx) {
      if (!ctx.body || ctx.body.kind !== "json") throw new Error("JSON body required");
      const req = ctx.body.value;
      if (!req || typeof req !== "object" || Array.isArray(req)) throw new Error("request body must be an object");
      const model = canonicalModelName(ctx.model);
      if (!model) throw new Error("model is required");
      if (req.input !== undefined && typeof req.input !== "string" && !Array.isArray(req.input)) {
        throw new Error("input must be a string or array");
      }

      const input = responsesInput(req);
      const requestBody = { model: model };
      const prompt = input.prompt || trimmed(req.prompt);
      if (prompt) requestBody.prompt = prompt;

      if (isNonEmptyMedia(req.image)) requestBody.image = req.image;
      if (isNonEmptyMedia(req.input_reference)) requestBody.input_reference = req.input_reference;

      const images = [];
      for (const item of [].concat(Array.isArray(req.images) ? req.images : [], input.images)) {
        if (isNonEmptyMedia(item) && !images.includes(item)) images.push(item);
      }
      if (images.length) requestBody.images = images;

      if (input.videos.length && !req.video && !req.reference_videos) {
        const spec = specFor(trimmed(ctx.upstreamModel) || model);
        if (spec && (spec.kind === "flashvsr" || spec.kind === "animate")) {
          requestBody.video = input.videos[0];
        } else {
          requestBody.reference_videos = input.videos;
        }
      }
      if (input.audios.length && !req.reference_audios) {
        requestBody.reference_audios = input.audios;
      }

      for (const field of FORWARDED_FIELDS) {
        if (field === "images") continue;
        if (hasOwn(req, field)) requestBody[field] = req[field];
      }

      const hasImage = Boolean(requestBody.image || requestBody.input_reference || requestBody.first_frame || images.length || (requestBody.reference_images || []).length);
      const upstream = trimmed(ctx.upstreamModel) || model;
      const action = modelIsPrompt(upstream)
        ? "prompt_optimization"
        : modelIsImage(upstream)
          ? hasImage
            ? "image_to_image"
            : "text_to_image"
          : hasImage || requestBody.video || (requestBody.reference_videos || []).length
            ? "image_to_video"
            : "text_to_video";

      return { kind: "submit", model: model, action: action, requestBody: requestBody };
    },
    renderEvents: function (ctx, task, previousState) {
      const status = String(task.status || "UNKNOWN").toUpperCase();
      const value = Number(String(task.progress || "").replace("%", ""));
      const progress = Number.isFinite(value) && value >= 0 && value <= 100 ? value : null;
      const state = { status: status, progress: progress };
      if (status === "SUCCESS") {
        const text = responsesOutputText(ctx, task);
        const events = previousState && previousState.status === status ? [] : text ? [{ type: "output", data: text }] : [];
        return { events: events, state: state, done: true };
      }
      if (status === "FAILURE") {
        return { events: [{ type: "error", code: "task_failed", message: trimmed(task.fail_reason) || "task failed" }], state: state, done: true };
      }
      if (previousState && previousState.status === status && previousState.progress === progress) {
        return { events: [], state: state, done: false };
      }
      const event = { type: "progress", message: status.toLowerCase() };
      if (progress !== null) event.progress = progress;
      return { events: [event], state: state, done: false };
    },
    renderFinal: function (ctx, task) {
      return {
        output: [
          {
            type: "message",
            status: "completed",
            role: "assistant",
            content: [
              {
                type: "output_text",
                text: responsesOutputText(ctx, task),
                annotations: [],
                logprobs: [],
              },
            ],
          },
        ],
        metadata: { vendor: "miorouter" },
      };
    },
  },
};

export function convertRequest(ctx, req) {
  const rawModel = trimmed(req.model).replace(/^mtree\//i, "");
  if (!rawModel) throw new Error("model is required");
  const body = req.body && typeof req.body === "object" && !Array.isArray(req.body) ? utils.json.clone(req.body) : {};
  body.model = "mtree/" + rawModel;

  const clientPath = trimmed(ctx && ctx.path);
  let suffix = "/v1/chat/completions";
  if (clientPath === "/v1/messages") suffix = "/v1/messages";
  else if (clientPath === "/v1/responses" && rawModel !== "Quenepa_plus_character") suffix = "/v1/responses";

  const out = {
    path: "/vendors/mtree/" + rawModel + suffix,
    body: body,
    stream: Boolean(req.stream),
    nativeResponse: true,
  };
  if (suffix === "/v1/messages") {
    out.headers = { "anthropic-version": "2023-06-01" };
  }
  return out;
}

export function convertResponse(_ctx, resp) {
  if (resp && resp.status >= 400) {
    let parsed = {};
    try {
      parsed = JSON.parse(resp.body || "{}");
    } catch (e) {
      parsed = {};
    }
    return {
      error: {
        status: resp.status,
        message: formatMioError(parsed, trimmed(resp.body) || "upstream HTTP " + resp.status),
      },
    };
  }
  return { body: (resp && resp.body) || "" };
}

export function convertStreamEvent(_ctx, input) {
  if (input && input.done) return {};
  return { events: [{ event: input.event, data: input.data }] };
}
