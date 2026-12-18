package mobile.kartsim.game;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertThrows;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.security.MessageDigest;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.zip.ZipEntry;
import java.util.zip.ZipOutputStream;
import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Rule;
import org.junit.Test;
import org.junit.rules.TemporaryFolder;

public class ClientImportTest {
    @Rule public TemporaryFolder root = new TemporaryFolder();

    @Test
    public void installsVerifiedPackageAndReplacesPreviousClient() throws Exception {
        File client = root.newFolder("client");
        Files.write(new File(client, "index.html").toPath(), "old".getBytes(StandardCharsets.UTF_8));
        install(client, fixture());
        assertEquals("game", new String(Files.readAllBytes(new File(client, "index.html").toPath()), StandardCharsets.UTF_8));
        assertEquals("race data", new String(Files.readAllBytes(new File(client, "p3553/test.rho").toPath()), StandardCharsets.UTF_8));
        assertFalse(new File(root.getRoot(), ".client-backup").exists());
    }

    @Test
    public void findsSinglePreparedClientBelowWrapperDirectory() throws Exception {
        File client = new File(root.getRoot(), "client");
        Map<String, String> wrapped = new LinkedHashMap<>();
        fixture().forEach((path, contents) -> wrapped.put("KartSim/client/dist/" + path, contents));
        wrapped.put("readme.txt", "wrapper metadata");
        install(client, wrapped);
        assertEquals("game", new String(Files.readAllBytes(
            new File(client, "index.html").toPath()), StandardCharsets.UTF_8));
        assertFalse(new File(client, "readme.txt").exists());
    }

    @Test
    public void rejectsAmbiguousPackages() throws Exception {
        File client = new File(root.getRoot(), "client");
        Map<String, String> archive = new LinkedHashMap<>();
        fixture().forEach((path, contents) -> {
            archive.put("old/" + path, contents);
            archive.put("new/" + path, contents);
        });
        assertThrows(IOException.class, () -> install(client, archive));
        assertFalse(client.exists());
    }

    @Test
    public void retainsPreviousClientOnChecksumMismatch() throws Exception {
        File client = root.newFolder("client");
        Files.write(new File(client, "index.html").toPath(), "old".getBytes(StandardCharsets.UTF_8));
        Map<String, String> archive = fixture();
        archive.put("p3553/test.rho", "modified");
        assertThrows(IOException.class, () -> install(client, archive));
        assertEquals("old", new String(Files.readAllBytes(new File(client, "index.html").toPath()), StandardCharsets.UTF_8));
        assertFalse(new File(root.getRoot(), ".client-import").exists());
    }

    @Test
    public void rejectsMissingResourceEvenWithMatchingPackageChecksums() throws Exception {
        File client = new File(root.getRoot(), "client");
        Map<String, String> archive = fixture();
        archive.remove("p3553/test.rho");
        sign(archive);
        assertThrows(IOException.class, () -> install(client, archive));
        assertFalse(client.exists());
    }

    @Test
    public void rejectsZipPathOutsideStaging() throws Exception {
        File client = new File(root.getRoot(), "client");
        Map<String, String> archive = fixture();
        archive.put("../escape", "bad");
        assertThrows(IOException.class, () -> install(client, archive));
        assertFalse(new File(root.getRoot(), "escape").exists());
    }

    @Test
    public void restoresAfterInterruptedActivation() throws Exception {
        File backup = root.newFolder(".client-backup");
        Files.write(new File(backup, "index.html").toPath(), "old".getBytes(StandardCharsets.UTF_8));
        File client = new File(root.getRoot(), "client");
        ClientImport.restore(client);
        assertEquals("old", new String(Files.readAllBytes(new File(client, "index.html").toPath()), StandardCharsets.UTF_8));
        assertFalse(backup.exists());
    }

    private static Map<String, String> fixture() throws Exception {
        String pack = "race data";
        Map<String, String> files = new LinkedHashMap<>();
        files.put("index.html", "game");
        files.put("assets/main.js", "console.log('fixture')");
        files.put("p3553/test.rho", pack);
        files.put("__p3553/archive-index", "fixture");
        files.put("__p3553/resources", new JSONObject().put("version", "p3553")
            .put("files", new JSONArray().put(new JSONObject().put("name", "test.rho")
                .put("size", pack.length()).put("sha256", hash(pack)))).toString());
        sign(files);
        return files;
    }

    private static void sign(Map<String, String> files) throws Exception {
        files.remove("KARTSIM-SHA256SUMS");
        StringBuilder sums = new StringBuilder();
        for (Map.Entry<String, String> entry : files.entrySet()) {
            sums.append(hash(entry.getValue())).append("  ").append(entry.getKey()).append('\n');
        }
        files.put("KARTSIM-SHA256SUMS", sums.toString());
    }

    private static String hash(String content) throws Exception {
        return java.util.HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256")
            .digest(content.getBytes(StandardCharsets.UTF_8)));
    }

    private static void install(File client, Map<String, String> entries) throws Exception {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        try (ZipOutputStream zip = new ZipOutputStream(bytes)) {
            for (Map.Entry<String, String> entry : entries.entrySet()) {
                zip.putNextEntry(new ZipEntry(entry.getKey()));
                zip.write(entry.getValue().getBytes(StandardCharsets.UTF_8));
                zip.closeEntry();
            }
        }
        ClientImport.installZip(new ByteArrayInputStream(bytes.toByteArray()), client, (files, size) -> {});
    }
}
