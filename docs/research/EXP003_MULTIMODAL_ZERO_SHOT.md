
## Transport hardening after validation-run diagnostics

The initial asynchronous run exposed upstream Gemini read timeouts when entire PDFs were embedded inline in `generateContent` requests. The implementation now uploads each PDF through the Gemini Files API and then references the returned `file_uri` during generation. This decouples document upload from model inference and follows Gemini's recommended approach for larger/reused PDF inputs. Uploaded files are deleted on a best-effort basis after classification (Gemini also expires uploaded files automatically).

The worker now defaults to one concurrent document, uses a 360-second per-document API-side job deadline, and the intelligence client treats network/read timeouts as retryable upstream errors rather than uncaught internal errors. Each document still receives at most three worker attempts; completed predictions remain persisted and are not repeated.
