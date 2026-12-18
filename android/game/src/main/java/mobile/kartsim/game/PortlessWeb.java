package mobile.kartsim.game;

import android.net.Uri;
import android.webkit.MimeTypeMap;
import android.webkit.ServiceWorkerController;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebView;
import androidx.webkit.WebMessageCompat;
import androidx.webkit.WebViewCompat;
import androidx.webkit.WebViewFeature;
import java.io.File;
import java.io.FileInputStream;
import java.io.FilterInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.util.Collections;
import java.util.HashMap;
import java.util.Set;
import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import org.json.JSONObject;

final class PortlessWeb {
    static final String ORIGIN = "https://appassets.androidplatform.net";
    private static final Set<String> ORIGINS = Collections.singleton(ORIGIN);
    private static final ThreadPoolExecutor REQUESTS = new ThreadPoolExecutor(
        2, 2, 30, TimeUnit.SECONDS, new ArrayBlockingQueue<>(2));
    private static final String CSP = "default-src 'self' blob: data:; "
        + "script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval' blob:; "
        + "style-src 'self' 'unsafe-inline'; connect-src 'self'; "
        + "frame-src 'none'; object-src 'none'; base-uri 'none'";
    private static boolean open;
    private volatile boolean active = true;
    private final File root;

    PortlessWeb(File client) throws IOException {
        root = client.getCanonicalFile();
    }

    static boolean supported() {
        return EmbeddedBackend.available()
            && WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER)
            && WebViewFeature.isFeatureSupported(WebViewFeature.DOCUMENT_START_SCRIPT);
    }

    static synchronized void start(File saves) throws IOException {
        if (!open) {
            open = EmbeddedBackend.open(saves.getAbsolutePath().getBytes(StandardCharsets.UTF_8));
            if (!open) throw new IOException("Could not open the in-app save store.");
        }
    }

    static synchronized void stop() {
        if (open) {
            EmbeddedBackend.close();
            open = false;
        }
    }

    void dispose() {
        active = false;
    }

    void attach(WebView view, String script) {
        ServiceWorkerController.getInstance().getServiceWorkerWebSettings().setBlockNetworkLoads(true);
        WebViewCompat.addWebMessageListener(view, "KartSimNative", ORIGINS, (web, message, origin, mainFrame, reply) -> {
            if (!active || !mainFrame || !allowed(origin) || message.getType() != WebMessageCompat.TYPE_STRING) return;
            String payload = message.getData();
            if (payload == null || payload.length() > 2 << 20) return;
            final JSONObject request;
            final long id;
            try {
                request = new JSONObject(payload);
                id = request.getLong("id");
                request.put("origin", ORIGIN);
            } catch (Exception invalid) {
                return;
            }
            try {
                REQUESTS.execute(() -> {
                    if (!active) return;
                    String result;
                    try {
                        byte[] response = EmbeddedBackend.dispatch(request.toString().getBytes(StandardCharsets.UTF_8));
                        if (response == null) throw new IOException("Native request failed");
                        JSONObject answer = new JSONObject(new String(response, StandardCharsets.UTF_8));
                        answer.put("id", id);
                        result = answer.toString();
                    } catch (Exception error) {
                        result = error(id, "Offline backend request failed");
                    }
                    String answer = result;
                    web.post(() -> {
                        if (active) reply.postMessage(answer);
                    });
                });
            } catch (RejectedExecutionException busy) {
                reply.postMessage(error(id, "Offline backend is busy"));
            }
        });
        WebViewCompat.addDocumentStartJavaScript(view, script, ORIGINS);
    }

    static boolean allowed(Uri uri) {
        return ORIGIN.equals(uri.getScheme() + "://" + uri.getEncodedAuthority());
    }

    WebResourceResponse serve(WebResourceRequest request) {
        if (!active || !allowed(request.getUrl())) return failure(403, "Forbidden");
        String method = request.getMethod();
        if (!method.equals("GET") && !method.equals("HEAD")) return failure(405, "Method Not Allowed");
        String path = request.getUrl().getPath();
        if (path == null || path.startsWith("/api/") || path.startsWith("/multiplayer/")) {
            return failure(404, "Not Found");
        }
        if (path.equals("/")) path = "/index.html";
        if (path.indexOf('\\') >= 0 || path.indexOf('\0') >= 0) return failure(403, "Forbidden");
        try {
            File file = new File(root, path.substring(1)).getCanonicalFile();
            if (!file.getPath().startsWith(root.getPath() + File.separator) || !file.isFile()) {
                return failure(404, "Not Found");
            }
            long size = file.length();
            HashMap<String, String> headers = new HashMap<>();
            headers.put("Accept-Ranges", "bytes");
            headers.put("Content-Security-Policy", CSP);
            headers.put("Cache-Control", "no-store");
            headers.put("X-Content-Type-Options", "nosniff");
            String value = request.getRequestHeaders().entrySet().stream()
                .filter(entry -> entry.getKey().equalsIgnoreCase("Range"))
                .map(java.util.Map.Entry::getValue).findFirst().orElse(null);
            ByteRange range = value == null ? null : ByteRange.parse(value, size);
            if (value != null && range == null) {
                headers.put("Content-Range", "bytes */" + size);
                return new WebResourceResponse("text/plain", null, 416, "Range Not Satisfiable", headers, null);
            }
            long length = range == null ? size : range.length();
            headers.put("Content-Length", Long.toString(length));
            if (range != null) {
                headers.put("Content-Range", "bytes " + range.start() + "-" + range.end() + "/" + size);
            }
            InputStream body = method.equals("HEAD") ? null : stream(file, range == null ? 0 : range.start(), length);
            return new WebResourceResponse(mime(file.getName()), null, range == null ? 200 : 206,
                range == null ? "OK" : "Partial Content", headers, body);
        } catch (IOException invalid) {
            return failure(404, "Not Found");
        }
    }

    private static InputStream stream(File file, long offset, long length) throws IOException {
        FileInputStream source = new FileInputStream(file);
        try {
            source.getChannel().position(offset);
        } catch (IOException error) {
            source.close();
            throw error;
        }
        return new FilterInputStream(source) {
            private long remaining = length;

            @Override public int read() throws IOException {
                if (remaining == 0) return -1;
                int value = in.read();
                if (value != -1) remaining--;
                return value;
            }

            @Override public int read(byte[] output, int at, int count) throws IOException {
                if (count == 0) return 0;
                if (remaining == 0) return -1;
                int received = in.read(output, at, (int) Math.min(count, remaining));
                if (received > 0) remaining -= received;
                return received;
            }

            @Override public long skip(long count) throws IOException {
                long skipped = in.skip(Math.max(0, Math.min(count, remaining)));
                remaining -= skipped;
                return skipped;
            }

            @Override public int available() throws IOException {
                return (int) Math.min(super.available(), remaining);
            }
        };
    }

    private static String mime(String path) {
        String suffix = path.substring(path.lastIndexOf('.') + 1).toLowerCase(java.util.Locale.ROOT);
        switch (suffix) {
            case "js":
            case "mjs": return "text/javascript";
            case "wasm": return "application/wasm";
            default:
                String type = MimeTypeMap.getSingleton().getMimeTypeFromExtension(suffix);
                return type != null ? type : "application/octet-stream";
        }
    }

    private static String error(long id, String reason) {
        return "{\"id\":" + id + ",\"error\":" + JSONObject.quote(reason) + "}";
    }

    private static WebResourceResponse failure(int status, String reason) {
        return new WebResourceResponse("text/plain", null, status, reason, Collections.emptyMap(), null);
    }
}
