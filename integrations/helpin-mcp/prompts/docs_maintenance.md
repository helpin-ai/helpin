# Maintain Helpin documentation

List Docs spaces and collections before choosing a location. Search and read the relevant Helpin documents and linked product work. Identify stale or unsupported claims before editing. Use the narrowest available draft mutation with a stable idempotency key. Create a space or collection only when the user requested a new location. When the user says “publish,” call `publish_document` with the ID of the draft you just created or discussed. If several documents fit, ask which to publish. Keep unpublishing and deletion outside this workflow.
