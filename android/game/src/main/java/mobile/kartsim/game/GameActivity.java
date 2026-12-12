package mobile.kartsim.game;

import android.app.Activity;
import android.net.Uri;
import android.os.Bundle;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.TextView;
import android.widget.Toast;
import java.io.File;
import java.util.Collections;

public final class GameActivity extends Activity {
    private WebView browser;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        showMessage("Starting the local KartSim server…");
        File local = getExternalFilesDir(null);
        if (local == null) {
            showMessage("App storage is unavailable.");
            return;
        }
        File web = new File(local, "client");
        boolean bundled = hasBundledClient();
        if (!bundled && !new File(web, "index.html").isFile()) {
            showMessage("Install the local KartSim client files in this app's files/client directory.");
            return;
        }
        new Thread(() -> {
            try {
                LocalServer.Session session = LocalServer.start(getApplicationContext(), web,
                    bundled ? new File(getApplicationInfo().sourceDir) : null);
                runOnUiThread(() -> {
                    if (isFinishing() || isDestroyed()) return;
                    if (session.portChanged) {
                        Toast.makeText(this, "Local port changed. Sign in again to access your saved records.",
                            Toast.LENGTH_LONG).show();
                    }
                    open(session.origin);
                });
            } catch (Exception error) {
                runOnUiThread(() -> {
                    if (!isFinishing() && !isDestroyed()) {
                        android.util.Log.w("KartSimLocal", "Startup failed: " + error.getClass().getSimpleName());
                        showMessage("The local server could not start. " + LocalServer.safeFailure(error)
                            + "\nDiagnostic tag: KartSimLocal");
                    }
                });
            }
        }, "kartsim-start").start();
    }

    private boolean hasBundledClient() {
        try (java.io.InputStream ignored = getAssets().open("client/index.html")) {
            return true;
        } catch (java.io.IOException missing) {
            return false;
        }
    }

    private void showMessage(String message) {
        TextView text = new TextView(this);
        text.setPadding(32, 24, 32, 24);
        text.setText(message);
        setContentView(text);
    }

    private void open(String origin) {
        browser = new WebView(this);
        WebSettings settings = browser.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        browser.setWebViewClient(new WebViewClient() {
            private boolean allowed(Uri url) {
                return origin.equals(url.getScheme() + "://" + url.getEncodedAuthority());
            }

            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                return !allowed(request.getUrl());
            }

            @Override
            public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
                if (allowed(request.getUrl())) return null;
                return new WebResourceResponse("text/plain", "UTF-8", 403, "Forbidden",
                    Collections.emptyMap(), null);
            }
        });
        setContentView(browser);
        browser.loadUrl(origin + "/");
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (browser != null) browser.onResume();
    }

    @Override
    protected void onPause() {
        if (browser != null) browser.onPause();
        super.onPause();
    }

    @Override
    protected void onDestroy() {
        if (browser != null) {
            setContentView(new TextView(this));
            browser.destroy();
        }
        super.onDestroy();
    }
}
