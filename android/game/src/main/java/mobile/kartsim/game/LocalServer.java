package mobile.kartsim.game;

import android.content.Context;
import android.content.SharedPreferences;
import android.util.Base64;
import java.io.BufferedReader;
import java.io.File;
import java.io.IOException;
import java.io.InputStreamReader;
import java.net.HttpURLConnection;
import java.net.Proxy;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.SecureRandom;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.TimeUnit;
import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;
import org.json.JSONObject;

final class LocalServer {
    private static final SecureRandom RANDOM = new SecureRandom();
    private static final int BASE64_FLAGS = Base64.URL_SAFE | Base64.NO_PADDING | Base64.NO_WRAP;
    private static Process process;
    private static String origin;

    private LocalServer() {}

    static final class Session {
        final String origin;
        final boolean portChanged;

        Session(String origin, boolean portChanged) {
            this.origin = origin;
            this.portChanged = portChanged;
        }
    }

    static synchronized Session start(Context context, File web, File apk) throws Exception {
        if (process != null && process.isAlive()) {
            return new Session(origin, false);
        }
        SharedPreferences preferences = context.getSharedPreferences("local-server", Context.MODE_PRIVATE);
        int preferred = preferences.getInt("port", 0);
        for (int port : new int[] {preferred, 0}) {
            try {
                origin = launch(context, web, apk, port);
                int actualPort = new URL(origin).getPort();
                preferences.edit().putInt("port", actualPort).apply();
                return new Session(origin, preferred != 0 && preferred != actualPort);
            } catch (PortInUse error) {
                if (port == 0) throw error;
            }
        }
        throw new IOException("Could not bind the local server.");
    }

    static synchronized void stop() throws IOException, InterruptedException {
        if (process == null) return;
        process.getOutputStream().close();
        if (!process.waitFor(7, TimeUnit.SECONDS)) {
            process.destroy();
            if (!process.waitFor(2, TimeUnit.SECONDS)) {
                process.destroyForcibly();
                if (!process.waitFor(2, TimeUnit.SECONDS)) throw new IOException("Local server is still running.");
            }
        }
        process = null;
        origin = null;
    }

    private static String launch(Context context, File web, File apk, int port) throws Exception {
        File executable = new File(context.getApplicationInfo().nativeLibraryDir, "libkartsimlocal.so");
        File saves = new File(context.getFilesDir(), "local-saves");
        byte[] key = random(32);
        java.util.List<String> command = new java.util.ArrayList<>(java.util.Arrays.asList(
            executable.getAbsolutePath(), "-listen", "127.0.0.1:" + port,
            "-data", saves.getAbsolutePath(), "-web", web.getAbsolutePath(), "-launch-key-stdin", "-exit-on-stdin-close"));
        if (apk != null) {
            command.add("-web-zip");
            command.add(apk.getAbsolutePath());
        }
        Process child = new ProcessBuilder(command).start();

        CompletableFuture<String> ready = new CompletableFuture<>();
        Thread output = new Thread(() -> {
            try (BufferedReader reader = new BufferedReader(
                    new InputStreamReader(child.getInputStream(), StandardCharsets.UTF_8))) {
                for (String line; (line = reader.readLine()) != null;) {
                    if (line.startsWith("KARTSIM_LOCAL_READY ")) {
                        ready.complete(line.substring("KARTSIM_LOCAL_READY ".length()));
                    }
                }
                int exit = child.waitFor();
                android.util.Log.i("KartSimLocal", "Local backend exit code: " + exit);
                if (exit == 4) ready.completeExceptionally(new PortInUse());
                else ready.completeExceptionally(new StartupExit(exit));
            } catch (Exception error) {
                ready.completeExceptionally(error);
            }
        }, "kartsim-ready");
        Thread errors = new Thread(() -> {
            try (java.io.InputStream stream = child.getErrorStream()) {
                byte[] buffer = new byte[1024];
                while (stream.read(buffer) != -1) {
                    // Drain the child without retaining local account or launch data.
                }
            } catch (IOException ignored) {
                // The pipe is closed when the child exits.
            }
        }, "kartsim-stderr");
        output.start();
        errors.start();

        try {
            // The open pipe ties the child to the Android app process across Activity recreation.
            java.io.OutputStream stdin = child.getOutputStream();
            stdin.write((Base64.encodeToString(key, BASE64_FLAGS) + "\n").getBytes(StandardCharsets.US_ASCII));
            stdin.flush();
            String candidate = new JSONObject(ready.get(10, TimeUnit.SECONDS)).getString("origin");
            if (!candidate.matches("http://127\\.0\\.0\\.1:[1-9][0-9]{0,4}")) {
                throw new IOException("Invalid local server origin.");
            }
            int actualPort = new URL(candidate).getPort();
            if (actualPort > 65535 || (port != 0 && port != actualPort)) {
                throw new IOException("Unexpected local server port.");
            }
            verifyHealth(candidate, key);
            process = child;
            return candidate;
        } catch (java.util.concurrent.ExecutionException error) {
            if (error.getCause() instanceof PortInUse) throw (PortInUse) error.getCause();
            throw error;
        } finally {
            if (process != child) {
                child.destroy();
                if (!child.waitFor(6, TimeUnit.SECONDS)) child.destroyForcibly();
            }
        }
    }

    private static void verifyHealth(String origin, byte[] key) throws Exception {
        String challenge = Base64.encodeToString(random(16), BASE64_FLAGS);
        HttpURLConnection connection = (HttpURLConnection) new URL(origin + "/multiplayer/healthz")
            .openConnection(Proxy.NO_PROXY);
        connection.setInstanceFollowRedirects(false);
        connection.setConnectTimeout(2000);
        connection.setReadTimeout(2500);
        connection.setRequestProperty("X-KartSim-Launch-Challenge", challenge);
        try {
            if (connection.getResponseCode() != 200) throw new IOException("Local health check failed.");
            byte[] bytes = new byte[1024];
            int length = 0;
            try (java.io.InputStream body = connection.getInputStream()) {
                while (length < bytes.length) {
                    int read = body.read(bytes, length, bytes.length - length);
                    if (read == -1) break;
                    length += read;
                }
            }
            if (length == bytes.length) throw new IOException("Invalid local health response size.");
            JSONObject health = new JSONObject(new String(bytes, 0, length, StandardCharsets.UTF_8));
            byte[] proof = Base64.decode(health.getString("launchProof"), BASE64_FLAGS);
            Mac mac = Mac.getInstance("HmacSHA256");
            mac.init(new SecretKeySpec(key, "HmacSHA256"));
            byte[] expected = mac.doFinal(("kartsim-local/health\n" + origin + "\n" + challenge)
                .getBytes(StandardCharsets.UTF_8));
            if (!health.optBoolean("ok") || !MessageDigest.isEqual(proof, expected)) {
                throw new IOException("Local server launch proof failed.");
            }
        } finally {
            connection.disconnect();
        }
    }

    static String safeFailure(Throwable error) {
        Throwable cause = error;
        while (cause instanceof java.util.concurrent.ExecutionException && cause.getCause() != null) {
            cause = cause.getCause();
        }
        if (cause instanceof StartupExit) return "Backend exit " + ((StartupExit) cause).code + ".";
        if (cause instanceof java.util.concurrent.TimeoutException) return "Startup timed out.";
        if (cause instanceof PortInUse) return "Local port unavailable.";
        return "Startup verification failed (" + cause.getClass().getSimpleName() + ").";
    }

    private static final class StartupExit extends IOException {
        final int code;
        StartupExit(int code) {
            super("Backend exited before readiness: " + code);
            this.code = code;
        }
    }

    private static byte[] random(int size) {
        byte[] bytes = new byte[size];
        RANDOM.nextBytes(bytes);
        return bytes;
    }

    private static final class PortInUse extends IOException {
        PortInUse() { super("The local port is already occupied."); }
    }
}
