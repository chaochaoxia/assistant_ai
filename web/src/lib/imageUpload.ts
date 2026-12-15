export const MAX_IMAGE_SIZE_MB = 5
export const MAX_IMAGE_BYTES = MAX_IMAGE_SIZE_MB * 1024 * 1024
const COMPRESS_TRIGGER_BYTES = 1.5 * 1024 * 1024 // 超过 1.5MB 自动无感压缩
const MAX_RAW_INPUT_BYTES = 25 * 1024 * 1024 // 防止超大文件导致浏览器内存抖动
const MAX_EDGE_PX = 1920 // 兼顾局内中文海克斯小字清晰度与视觉模型速度

const ALLOWED_MIMES = new Set(['image/jpeg', 'image/png', 'image/webp'])

export interface PreparedImage {
  file: File
  compressed: boolean
  originalSize: number
  finalSize: number
}

export function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}

/**
 * 上传前校验图片格式与大小：
 * - 允许 PNG / JPG / WebP（与后端一致，单张上限 5MB）
 * - 小于 1.5MB 且格式合规时原图直传，不损失任何画质
 * - 超过 1.5MB 或非标准截图格式（如 BMP）时自动用 Canvas 缩放至 <=1920px 并转为 WebP 压缩
 */
export async function prepareImageForUpload(rawFile: File): Promise<PreparedImage> {
  if (!rawFile.type.startsWith('image/')) {
    throw new Error('仅支持上传图片文件（PNG / JPG / WebP）')
  }
  if (rawFile.size === 0) {
    throw new Error('图片文件为空')
  }
  if (rawFile.size > MAX_RAW_INPUT_BYTES) {
    throw new Error(`原始图片过大（${formatFileSize(rawFile.size)}），请裁剪后重试`)
  }

  // 合规且小于 1.5MB：直接原图上传
  if (ALLOWED_MIMES.has(rawFile.type) && rawFile.size <= COMPRESS_TRIGGER_BYTES) {
    return {
      file: rawFile,
      compressed: false,
      originalSize: rawFile.size,
      finalSize: rawFile.size,
    }
  }

  // 自动 Canvas 压缩（优先 WebP，保证 4K 截图也能秒传且字迹清晰）
  const compressedFile = await compressImageToWebP(rawFile)
  if (!ALLOWED_MIMES.has(compressedFile.type)) {
    throw new Error('仅支持 PNG / JPG / WebP 格式图片')
  }
  if (compressedFile.size > MAX_IMAGE_BYTES) {
    throw new Error(
      `图片压缩后仍为 ${formatFileSize(compressedFile.size)}，超过单张 ${MAX_IMAGE_SIZE_MB}MB 上限，请适当裁剪后再上传`,
    )
  }

  return {
    file: compressedFile,
    compressed: true,
    originalSize: rawFile.size,
    finalSize: compressedFile.size,
  }
}

async function compressImageToWebP(file: File): Promise<File> {
  const img = await loadHTMLImage(file)
  const { width, height } = fitDimensions(img.naturalWidth || img.width, img.naturalHeight || img.height, MAX_EDGE_PX)

  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')
  if (!ctx) {
    if (file.size <= MAX_IMAGE_BYTES && ALLOWED_MIMES.has(file.type)) {
      return file
    }
    throw new Error(`图片超过 ${MAX_IMAGE_SIZE_MB}MB 上限且当前浏览器不支持自动压缩`)
  }

  ctx.imageSmoothingEnabled = true
  ctx.imageSmoothingQuality = 'high'
  ctx.drawImage(img, 0, 0, width, height)

  const baseName = file.name.replace(/\.[^.]+$/, '') || 'screenshot'

  // 先尝试 WebP 0.85，若仍偏大降档至 0.72，最后兜底 JPEG 0.80
  const attempts: Array<{ mime: string; quality: number; ext: string }> = [
    { mime: 'image/webp', quality: 0.85, ext: '.webp' },
    { mime: 'image/webp', quality: 0.72, ext: '.webp' },
    { mime: 'image/jpeg', quality: 0.8, ext: '.jpg' },
  ]

  let bestBlob: Blob | null = null
  let bestExt = '.webp'
  for (const step of attempts) {
    const blob = await canvasToBlob(canvas, step.mime, step.quality)
    if (!blob || !ALLOWED_MIMES.has(blob.type)) continue
    if (!bestBlob || blob.size < bestBlob.size) {
      bestBlob = blob
      bestExt = step.ext
    }
    if (blob.size <= MAX_IMAGE_BYTES) {
      bestBlob = blob
      bestExt = step.ext
      break
    }
  }

  if (!bestBlob) {
    return file
  }

  // 如果原图本身就合规且比压缩后更小，保留原图
  if (ALLOWED_MIMES.has(file.type) && file.size <= MAX_IMAGE_BYTES && file.size <= bestBlob.size) {
    return file
  }

  return new File([bestBlob], `${baseName}${bestExt}`, {
    type: bestBlob.type,
    lastModified: Date.now(),
  })
}

function fitDimensions(w: number, h: number, maxEdge: number): { width: number; height: number } {
  if (w <= maxEdge && h <= maxEdge) {
    return { width: Math.max(1, w), height: Math.max(1, h) }
  }
  const ratio = Math.min(maxEdge / w, maxEdge / h)
  return {
    width: Math.max(1, Math.round(w * ratio)),
    height: Math.max(1, Math.round(h * ratio)),
  }
}

function loadHTMLImage(file: File): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file)
    const img = new Image()
    img.onload = () => {
      URL.revokeObjectURL(url)
      resolve(img)
    }
    img.onerror = () => {
      URL.revokeObjectURL(url)
      reject(new Error('无法读取该图片文件，请确认文件未损坏'))
    }
    img.src = url
  })
}

function canvasToBlob(canvas: HTMLCanvasElement, mime: string, quality: number): Promise<Blob | null> {
  return new Promise((resolve) => {
    canvas.toBlob((blob) => resolve(blob), mime, quality)
  })
}
