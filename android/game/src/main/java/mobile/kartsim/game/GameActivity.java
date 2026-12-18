package mobile.kartsim.game;

import android.app.Activity;
import android.content.Intent;
import android.graphics.Insets;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.view.View;
import android.view.WindowInsets;
import android.window.OnBackInvokedDispatcher;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.ServiceWorkerController;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;
import java.io.File;
import java.util.Collections;
import java.util.concurrent.atomic.AtomicBoolean;

public final class GameActivity extends Activity {
    private static final int PICK_ZIP = 101;
    private static final int PICK_FOLDER = 102;
    private static final AtomicBoolean IMPORTING = new AtomicBoolean();
    private static final Object START_LOCK = new Object();
    private WebView browser;
    private PortlessWeb portless;
    private File client;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        if (Build.VERSION.SDK_INT >= 33) {
            getOnBackInvokedDispatcher().registerOnBackInvokedCallback(
                OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::onBackPressed);
        }
        showMessage("Starting the local KartSim server…");
        File local = getExternalFilesDir(null);
        if (local == null) {
            showMessage("App storage is unavailable.");
            return;
        }
        client = new File(local, "client");
        if (IMPORTING.get()) {
            showMessage("Game files are being imported.", true);
            return;
        }
        try {
            ClientImport.restore(client);
        } catch (java.io.IOException error) {
            showMessage(error.getMessage(), true);
            return;
        }
        boolean bundled = hasBundledClient();
        if (!bundled && !new File(client, "index.html").isFile()) {
            showImportOptions("Choose prepared KartSim game files to install for offline play.");
            return;
        }
        boolean preferPortless = getPreferences(MODE_PRIVATE).getBoolean("portless", false);
        boolean usePortless = preferPortless && new File(client, "index.html").isFile() && PortlessWeb.supported();
        new Thread(() -> {
            try {
                LocalServer.Session session;
                synchronized (START_LOCK) {
                    if (usePortless) {
                        LocalServer.stop();
                        PortlessWeb.start(new File(getFilesDir(), "local-saves"));
                        String script = readPortlessScript();
                        PortlessWeb transport = new PortlessWeb(client);
                        runOnUiThread(() -> {
                            if (!isFinishing() && !isDestroyed()) {
                                try {
                                    open(PortlessWeb.ORIGIN, transport, script);
                                } catch (RuntimeException error) {
                                    switchToLoopback("Could not attach the in-app backend.");
                                }
                            }
                        });
                        return;
                    }
                    PortlessWeb.stop();
                    session = LocalServer.start(getApplicationContext(), client,
                        bundled ? new File(getApplicationInfo().sourceDir) : null);
                }
                runOnUiThread(() -> {
                    if (isFinishing() || isDestroyed()) return;
                    if (session.portChanged) {
                        Toast.makeText(this, "Local port changed. Sign in again to access your saved records.",
                            Toast.LENGTH_LONG).show();
                    }
                    if (preferPortless) {
                        Toast.makeText(this, "In-app mode unavailable. Using local server.", Toast.LENGTH_LONG).show();
                    }
                    open(session.origin, null, null);
                });
            } catch (Exception error) {
                runOnUiThread(() -> {
                    if (!isFinishing() && !isDestroyed()) {
                        if (usePortless) {
                            switchToLoopback("Could not start the in-app backend.");
                            return;
                        }
                        android.util.Log.w("KartSimLocal", "Startup failed: " + error.getClass().getSimpleName());
                        showMessage("The local server could not start. " + LocalServer.safeFailure(error)
                            + "\nDiagnostic tag: KartSimLocal", true);
                    }
                });
            }
        }, "kartsim-start").start();
    }

    private String readPortlessScript() throws java.io.IOException {
        try (java.io.BufferedReader reader = new java.io.BufferedReader(new java.io.InputStreamReader(
                getAssets().open("portless.js"), java.nio.charset.StandardCharsets.UTF_8))) {
            StringBuilder result = new StringBuilder();
            for (String line; (line = reader.readLine()) != null;) result.append(line).append('\n');
            return result.toString();
        }
    }

    private void switchToLoopback(String reason) {
        getPreferences(MODE_PRIVATE).edit().putBoolean("portless", false).apply();
        Toast.makeText(this, reason + " Switching to local server.", Toast.LENGTH_LONG).show();
        recreate();
    }

    private void showImportOptions(String message) {
        LinearLayout panel = new LinearLayout(this);
        panel.setOrientation(LinearLayout.VERTICAL);
        panel.setPadding(32, 24, 32, 24);
        TextView text = new TextView(this);
        text.setText(message);
        panel.addView(text);
        Button zip = new Button(this);
        zip.setText("Import game ZIP");
        zip.setOnClickListener(view -> pickGameFiles(false));
        panel.addView(zip);
        Button folder = new Button(this);
        folder.setText("Import game folder");
        folder.setOnClickListener(view -> pickGameFiles(true));
        panel.addView(folder);
        if (new File(client, "index.html").isFile() || hasBundledClient()) {
            Button play = new Button(this);
            play.setText("Play installed game");
            play.setOnClickListener(view -> recreate());
            panel.addView(play);
        }
        showContent(panel);
    }

    private void pickGameFiles(boolean folder) {
        Intent picker = new Intent(folder ? Intent.ACTION_OPEN_DOCUMENT_TREE : Intent.ACTION_OPEN_DOCUMENT);
        if (!folder) {
            picker.setType("application/zip");
            picker.addCategory(Intent.CATEGORY_OPENABLE);
        }
        startActivityForResult(picker, folder ? PICK_FOLDER : PICK_ZIP);
    }

    @Override
    protected void onActivityResult(int request, int result, Intent data) {
        super.onActivityResult(request, result, data);
        if ((request != PICK_ZIP && request != PICK_FOLDER) || result != RESULT_OK
                || data == null || data.getData() == null || client == null) return;
        if (!IMPORTING.compareAndSet(false, true)) return;
        Uri uri = data.getData();
        TextView status = new TextView(this);
        status.setPadding(32, 24, 32, 24);
        status.setText("Reading game files…");
        showContent(status);
        new Thread(() -> {
            String failure = null;
            try {
                ClientImport.install(getContentResolver(), uri, request == PICK_FOLDER, client,
                    (files, bytes) -> runOnUiThread(() -> status.setText(
                        "Importing and checking files… " + files + " files, " + (bytes / (1024 * 1024)) + " MiB")));
            } catch (java.io.IOException | RuntimeException error) {
                failure = error.getMessage();
                if (failure == null) failure = "Could not read the selected game files.";
            } finally {
                IMPORTING.set(false);
            }
            String message = failure;
            runOnUiThread(() -> {
                if (isFinishing() || isDestroyed()) return;
                if (message == null) recreate();
                else showImportOptions("Import failed. " + message);
            });
        }, "kartsim-import").start();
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
        showContent(panel);
    }

    private void open(String origin, PortlessWeb transport, String script) {
        portless = transport;
        browser = new WebView(this);
        if (transport == null) {
            ServiceWorkerController.getInstance().getServiceWorkerWebSettings().setBlockNetworkLoads(false);
        } else {
            transport.attach(browser, script);
        }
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
                if (transport != null) return transport.serve(request);
                if (allowed(request.getUrl())) return null;
                return new WebResourceResponse("text/plain", "UTF-8", 403, "Forbidden",
                    Collections.emptyMap(), null);
            }
        });
        showContent(browser);
        browser.loadUrl(origin + "/");
    }

    private void showContent(View content) {
        FrameLayout frame = new FrameLayout(this);
        frame.addView(content);
        if (Build.VERSION.SDK_INT >= 30) {
            frame.setOnApplyWindowInsetsListener((view, insets) -> {
                Insets safe = insets.getInsets(WindowInsets.Type.systemBars()
                    | WindowInsets.Type.displayCutout());
                view.setPadding(safe.left, safe.top, safe.right, safe.bottom);
                return insets;
            });
        } else {
            frame.setFitsSystemWindows(true);
        }
        setContentView(frame);
    }

    private void recover(WebView view, String message) {
        if (browser != view) return;
        browser = null;
        boolean experimental = portless != null;
        disposeTransport();
        if (experimental) {
            switchToLoopback(message);
        } else {
            showMessage(message, true);
        }
        view.destroy();
    }

    @Override
    public void onBackPressed() {
        if (browser == null) {
            finish();
            return;
        }
        boolean inApp = portless != null;
        String[] actions = PortlessWeb.supported() && new File(client, "index.html").isFile()
            ? new String[] {"Resume", "Manage game files", "Close game",
                inApp ? "Use local server" : "Try in-app backend"}
            : new String[] {"Resume", "Manage game files", "Close game"};
        new android.app.AlertDialog.Builder(this)
            .setItems(actions, (dialog, option) -> {
                if (option == 1) {
                    WebView view = browser;
                    browser = null;
                    disposeTransport();
                    showImportOptions("Choose a replacement game ZIP or folder.");
                    view.destroy();
                } else if (option == 2) {
                    finish();
                } else if (option == 3) {
                    new android.app.AlertDialog.Builder(this)
                        .setMessage("Changing the backend keeps your account records. Sign-in, browser preferences, "
                            + "ghosts and map drafts are stored separately in each mode.")
                        .setNegativeButton("Cancel", null)
                        .setPositiveButton("Switch backend", (confirm, button) -> {
                            getPreferences(MODE_PRIVATE).edit().putBoolean("portless", !inApp).apply();
                            recreate();
                        }).show();
                }
            })
            .show();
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

    private void disposeTransport() {
        if (portless != null) {
            portless.dispose();
            portless = null;
        }
    }

    @Override
    protected void onDestroy() {
        if (browser != null) {
            setContentView(new TextView(this));
            browser.destroy();
        }
        disposeTransport();
        super.onDestroy();
    }
}
