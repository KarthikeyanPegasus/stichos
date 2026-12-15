interface Env {
  API_ORIGIN: string;
}

export const onRequest: PagesFunction<Env> = async ({ request, env }) => {
  const source = new URL(request.url);
  const target = new URL(source.pathname + source.search, env.API_ORIGIN);

  // Keep the browser's original Origin, cookies and CSRF headers while proxying
  // the API through the Pages hostname.
  return fetch(new Request(target, request));
};
