package mobile.kartsim.game;

import android.app.Activity;
import android.net.Uri;
import android.os.Bundle;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.LinearLayout;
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
            showMessage("Install the local KartSim client files in this app's files/client directory.", true);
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
                            + "\nDiagnostic tag: KartSimLocal", true);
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
        showMessage(message, false);
    }

    private void showMessage(String message, boolean retry) {
        LinearLayout panel = new LinearLayout(this);
        panel.setOrientation(LinearLayout.VERTICAL);
        panel.setPadding(32, 24, 32, 24);
        TextView text = new TextView(this);
        text.setText(message);
        panel.addView(text);
        if (retry) {
            Button button = new Button(this);
            button.setText("Retry");
            button.setOnClickListener(view -> recreate());
            panel.addView(button);
        }
        setContentView(panel);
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
            public boolean onRenderProcessGone(WebView view, RenderProcessGoneDetail detail) {
                recover(view, "The game display stopped. Retry to reopen KartSim Mobile.");
                return true;
            }

            @Override
            public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
                if (request.isForMainFrame()) {
                    recover(view, "The local game page could not load. Retry to reopen KartSim Mobile.");
                }
            }

            @Override
            public void onReceivedHttpError(WebView view, WebResourceRequest request, WebResourceResponse response) {
                if (request.isForMainFrame()) {
                    recover(view, "The local game page returned HTTP " + response.getStatusCode()
                        + ". Retry to reopen KartSim Mobile.");
                }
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

    private void recover(WebView view, String message) {
        if (browser != view) return;
        browser = null;
        showMessage(message, true);
        view.destroy();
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
