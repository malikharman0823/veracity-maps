import axios from 'axios'

const client = axios.create({
  baseURL: '/api/base-layer',
  timeout: 120000,
})

export function extractErrorMessage(err) {
  const data = err?.response?.data
  if (data?.error?.message) {
    return data.error.details ? `${data.error.message}: ${data.error.details}` : data.error.message
  }
  if (data?.message) return data.message
  return err?.message || 'Unexpected request error'
}

export async function analyzeTileURL(urlTemplate) {
  const { data } = await client.post('/analyze-url', { url_template: urlTemplate })
  return data.analysis
}

export async function testTileURL(urlTemplate, credentials) {
  const payload = { url_template: urlTemplate }
  if (credentials) payload.credentials = credentials
  const { data } = await client.post('/test-url', payload)
  return data
}

export async function uploadRasterFile(file, onUploadProgress) {
  const formData = new FormData()
  formData.append('file', file)
  const { data } = await client.post('/upload', formData, {
    headers: { 'Content-Type': 'multipart/form-data' },
    onUploadProgress: (evt) => {
      if (onUploadProgress && evt.total) {
        onUploadProgress(Math.round((evt.loaded * 100) / evt.total))
      }
    },
  })
  return data
}

export async function selectPDFPage(fileId, page) {
  const { data } = await client.post(`/file/${fileId}/page`, { page })
  return data
}

export async function applyGeoreference({ fileId, gcps, method, targetCrs }) {
  const { data } = await client.post('/georeference', {
    file_id: fileId,
    gcps,
    method,
    target_crs: targetCrs,
  })
  return data
}

export async function startExportJob(payload) {
  const { data } = await client.post('/export', payload)
  return data
}

export async function getJobProgress(jobId) {
  const { data } = await client.get(`/job/${jobId}/progress`)
  return data.job
}

export async function cancelJob(jobId) {
  const { data } = await client.delete(`/job/${jobId}`)
  return data
}

export function getExportDownloadURL(jobId) {
  return `/api/base-layer/export/${jobId}/download`
}

export function getExportTileTemplateURL(jobId) {
  return `${window.location.origin}/api/base-layer/export/${jobId}/preview/{z}/{x}/{y}.png`
}
