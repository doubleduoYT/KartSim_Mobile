package mobile.kartsim.game;

import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.util.Base64;

public final class EmbeddedJniSmoke {
    public static void main(String[] args) {
        if (!EmbeddedBackend.available()) throw new AssertionError("JNI library did not load");
        byte[] saves = Path.of(args[0]).toAbsolutePath().toString().getBytes(StandardCharsets.UTF_8);
        if (!EmbeddedBackend.open(saves)) throw new AssertionError("JNI open failed");
        try {
            if (EmbeddedBackend.open(saves)) throw new AssertionError("Second open succeeded");
            byte[] request = ("{\"origin\":\"https://appassets.androidplatform.net\","
                + "\"method\":\"GET\",\"path\":\"/multiplayer/auth/config\"}").getBytes(StandardCharsets.UTF_8);
            byte[] reply = EmbeddedBackend.dispatch(request);
            if (reply == null) throw new AssertionError("JNI dispatch returned null");
            String json = new String(reply, StandardCharsets.UTF_8);
            String encoded = json.replaceFirst(".*\"body\":\"([^\"]+)\".*", "$1");
            String body = new String(Base64.getDecoder().decode(encoded), StandardCharsets.UTF_8);
            if (!json.contains("\"status\":200") || !body.contains("https://appassets.androidplatform.net")) {
                throw new AssertionError("Unexpected embedded auth configuration");
            }
        } finally {
            EmbeddedBackend.close();
        }
        if (!EmbeddedBackend.open(saves)) throw new AssertionError("JNI close did not release save lock");
        EmbeddedBackend.close();
        System.out.println("PASS: Java JNI open, byte response and save-lock release");
    }
}
