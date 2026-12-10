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
  listApplications: () => request("/api/v1/applications"),
  getApplication: (id) => request(`/api/v1/applications/${id}`),
  createApplication: (body) =>
    request("/api/v1/applications", { method: "POST", body: JSON.stringify(body) }),
  sampleLogs: (id, body) =>
    request(`/api/v1/applications/${id}/sample`, { method: "POST", body: JSON.stringify(body) }),
  generateParser: (id, body) =>
    request(`/api/v1/applications/${id}/generate-parser`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
};
