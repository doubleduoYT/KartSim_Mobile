package mobile.kartsim.input;

import android.app.Activity;
import android.graphics.Color;
import android.graphics.Insets;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.view.WindowInsets;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import androidx.webkit.WebViewAssetLoader;
import java.io.IOException;
import java.util.Collections;

public final class ProbeActivity extends Activity {
    private static final String ORIGIN = "https://appassets.androidplatform.net";
    private static final String START_PAGE = ORIGIN + "/assets/input/index.html";
    private WebView browser;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);

        browser = new WebView(this);
        browser.setBackgroundColor(Color.rgb(17, 24, 39));
        browser.getSettings().setJavaScriptEnabled(true);
        browser.getSettings().setAllowFileAccess(false);
        browser.getSettings().setAllowContentAccess(false);
        browser.getSettings().setMixedContentMode(android.webkit.WebSettings.MIXED_CONTENT_NEVER_ALLOW);

        WebViewAssetLoader loader = new WebViewAssetLoader.Builder()
            .addPathHandler("/assets/input/", path -> {
                String mime = switch (path) {
                    case "index.html" -> "text/html";
                    case "input.mjs", "probe.mjs" -> "text/javascript";
                    default -> null;
                };
                if (mime == null) {
                    return forbidden();
                }
                try {
                    return new WebResourceResponse(mime, "UTF-8", getAssets().open("input/" + path));
                } catch (IOException missingAsset) {
                    return new WebResourceResponse("text/plain", "UTF-8", 404, "Not Found", Collections.emptyMap(), null);
                }
            })
            .build();
        browser.setWebViewClient(new WebViewClient() {
            @Override
            public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
                return !START_PAGE.equals(request.getUrl().toString());
            }

            @Override
            public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
                Uri url = request.getUrl();
                if (!ORIGIN.equals(url.getScheme() + "://" + url.getAuthority())) {
                    return forbidden();
                }
                WebResourceResponse response = loader.shouldInterceptRequest(url);
                return response != null ? response : forbidden();
            }
        });

        FrameLayout layout = new FrameLayout(this);
        layout.setBackgroundColor(Color.rgb(17, 24, 39));
        layout.addView(browser);
        if (Build.VERSION.SDK_INT >= 30) {
            layout.setOnApplyWindowInsetsListener((view, insets) -> {
                Insets safe = insets.getInsets(WindowInsets.Type.systemBars() | WindowInsets.Type.displayCutout());
                view.setPadding(safe.left, safe.top, safe.right, safe.bottom);
                return insets;
            });
        } else {
            layout.setFitsSystemWindows(true);
        }
        setContentView(layout);
        browser.loadUrl(START_PAGE);
    }

    private static WebResourceResponse forbidden() {
        return new WebResourceResponse("text/plain", "UTF-8", 403, "Forbidden", Collections.emptyMap(), null);
    }

    @Override
    protected void onResume() {
        super.onResume();
        browser.onResume();
        browser.evaluateJavascript("window.dispatchEvent(new Event('probe-resume'))", null);
    }

    @Override
    protected void onPause() {
        browser.evaluateJavascript("window.dispatchEvent(new Event('probe-pause'))", null);
        browser.onPause();
        super.onPause();
    }

    @Override
    protected void onDestroy() {
        ((FrameLayout) browser.getParent()).removeView(browser);
        browser.destroy();
        super.onDestroy();
    }
}
