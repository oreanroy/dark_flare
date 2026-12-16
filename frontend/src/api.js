async function request(path, options = {}) {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json", ...(options.headers || {}) },
    ...options,
  });
  const text = await res.text();
  let data = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = { error: text };
  }
  if (!res.ok) {
    throw new Error(data?.error || res.statusText);
  }
  return data;
}

export const api = {
  catalog: () => request("/api/v1/catalog"),
  listGrafanaTokens: () => request("/api/v1/grafana/tokens"),
  createGrafanaToken: (body) =>
    request("/api/v1/grafana/tokens", { method: "POST", body: JSON.stringify(body) }),
  grafanaDashboards: (body) =>
    request("/api/v1/grafana/dashboards", { method: "POST", body: JSON.stringify(body) }),
  grafanaPanels: (body) =>
    request("/api/v1/grafana/panels", { method: "POST", body: JSON.stringify(body) }),
  listApplications: () => request("/api/v1/applications"),
  getApplication: (id) => request(`/api/v1/applications/${id}`),
  createApplication: (body) =>
    request("/api/v1/applications", { method: "POST", body: JSON.stringify(body) }),
  updateConnector: (id, body) =>
    request(`/api/v1/applications/${id}/connector`, { method: "PUT", body: JSON.stringify(body) }),
  getSamples: (id) => request(`/api/v1/applications/${id}/samples`),
  sampleLogs: (id, body) =>
    request(`/api/v1/applications/${id}/samples`, { method: "POST", body: JSON.stringify(body) }),
  resetSamples: (id) => request(`/api/v1/applications/${id}/samples`, { method: "DELETE" }),
  generateParser: (id, body) =>
    request(`/api/v1/applications/${id}/parser`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  getMetadataSchema: (id) => request(`/api/v1/applications/${id}/metadata`),
  identifyMetadataFields: (id, body = {}) =>
    request(`/api/v1/applications/${id}/metadata/identify`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  saveMetadataSchema: (id, body) =>
    request(`/api/v1/applications/${id}/metadata`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  getExtractor: (id) => request(`/api/v1/applications/${id}/extractor`),
  generateExtractor: (id) =>
    request(`/api/v1/applications/${id}/extractor`, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  saveExtractor: (id, body) =>
    request(`/api/v1/applications/${id}/extractor`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  getSync: (id) => request(`/api/v1/applications/${id}/sync`),
  saveSync: (id, body) =>
    request(`/api/v1/applications/${id}/sync`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  getAnalyse: (id) => request(`/api/v1/applications/${id}/analyse`),
  saveAnalyse: (id, body) =>
    request(`/api/v1/applications/${id}/analyse`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  listIncidents: (id, status = "open") =>
    request(`/api/v1/applications/${id}/incidents?status=${encodeURIComponent(status)}`),
  getRules: (id) => request(`/api/v1/applications/${id}/rules`),
  generateRules: (id) =>
    request(`/api/v1/applications/${id}/rules/generate`, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  scanRules: (id) =>
    request(`/api/v1/applications/${id}/rules/scan`, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  setRuleEnabled: (id, ruleId, enabled) =>
    request(`/api/v1/applications/${id}/rules/${ruleId}`, {
      method: "PUT",
      body: JSON.stringify({ enabled }),
    }),
  listInvestigations: (id) => request(`/api/v1/applications/${id}/investigations`),
  getInvestigation: (id, investigationId) =>
    request(`/api/v1/applications/${id}/investigations/${investigationId}`),
  createInvestigation: (id, body) =>
    request(`/api/v1/applications/${id}/investigations`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  deleteInvestigation: (id, investigationId) =>
    request(`/api/v1/applications/${id}/investigations/${investigationId}`, { method: "DELETE" }),
  listFindings: (id, incidentId) => {
    const q = incidentId ? `?incident_id=${encodeURIComponent(incidentId)}` : "";
    return request(`/api/v1/applications/${id}/findings${q}`);
  },
  previewExtractor: (id, body = null) =>
    body
      ? request(`/api/v1/applications/${id}/extractor/preview`, {
          method: "POST",
          body: JSON.stringify(body),
        })
      : request(`/api/v1/applications/${id}/extractor/preview`),
};
