package mobile.kartsim.game;

import android.content.ContentResolver;
import android.database.Cursor;
import android.net.Uri;
import android.provider.DocumentsContract;
import java.io.BufferedInputStream;
import java.io.BufferedReader;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.HashMap;
import java.util.Map;
import java.util.zip.ZipEntry;
import java.util.zip.ZipInputStream;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

final class ClientImport {
    private static final String CHECKSUMS = "KARTSIM-SHA256SUMS";
    private static final String RESOURCE_INDEX = "__p3553/resources";
    private static final String ARCHIVE_INDEX = "__p3553/archive-index";
    private static final long MAX_BYTES = 20L * 1024 * 1024 * 1024;
    private static final int MAX_FILES = 20_000;
    private static final int MAX_METADATA = 4 * 1024 * 1024;

    interface Progress {
        void update(int files, long bytes);
    }

    private final File staging;
    private final Map<String, Entry> files = new HashMap<>();
    private final Progress progress;
    private long bytes;
    private File clientRoot;

    private record Entry(long size, String digest) {}

    private ClientImport(File staging, Progress progress) {
        this.staging = staging;
        this.progress = progress;
    }

    static void install(ContentResolver resolver, Uri source, boolean folder, File client, Progress progress)
            throws IOException {
        if (folder) {
            install(client, progress, importer -> {
                String root = DocumentsContract.getTreeDocumentId(source);
                importer.copyFolder(resolver, source, root, "", 0);
            });
        } else {
            try (InputStream stream = open(resolver, source)) {
                installZip(stream, client, progress);
            }
        }
    }

    static void installZip(InputStream stream, File client, Progress progress) throws IOException {
        try (ZipInputStream zip = new ZipInputStream(new BufferedInputStream(stream))) {
            install(client, progress, importer -> {
                int entries = 0;
                for (ZipEntry entry; (entry = zip.getNextEntry()) != null;) {
                    if (++entries > MAX_FILES) throw new IOException("The ZIP has too many entries.");
                    if (entry.isDirectory()) {
                        if (zip.read() != -1) throw new IOException("Invalid ZIP directory entry.");
                    } else {
                        importer.copy(entry.getName(), zip);
                    }
                    zip.closeEntry();
                }
            });
        }
    }

    private interface Copier {
        void copy(ClientImport importer) throws IOException;
    }

    private static void install(File client, Progress progress, Copier copier) throws IOException {
        File staging = sibling(client, ".client-import");
        File backup = sibling(client, ".client-backup");
        restore(client);
        remove(backup);
        remove(staging);
        if (!staging.mkdir()) throw new IOException("Could not create the import directory.");
        try {
            ClientImport importer = new ClientImport(staging, progress);
            copier.copy(importer);
            File verified = importer.verify();
            if (client.exists() && !client.renameTo(backup)) {
                throw new IOException("Could not preserve the existing game files.");
            }
            if (!verified.renameTo(client)) {
                restore(client);
                throw new IOException("Could not activate the imported game files.");
            }
        } finally {
            remove(staging);
        }
        // Activation is complete even if a provider temporarily prevents cleanup.
        try {
            remove(backup);
        } catch (IOException ignored) {
            // restore() will retry cleanup on the next install.
        }
    }

    static void restore(File client) throws IOException {
        File backup = sibling(client, ".client-backup");
        if (!client.exists() && backup.exists() && !backup.renameTo(client)) {
            throw new IOException("Could not restore the previous game files.");
        }
    }

    private static File sibling(File client, String name) {
        return new File(client.getParentFile(), name);
    }

    private void copyFolder(ContentResolver resolver, Uri tree, String parent, String prefix, int depth)
            throws IOException {
        if (depth > 24) throw new IOException("The selected folder is nested too deeply.");
        Uri children = DocumentsContract.buildChildDocumentsUriUsingTree(tree, parent);
        String[] projection = {
            DocumentsContract.Document.COLUMN_DOCUMENT_ID,
            DocumentsContract.Document.COLUMN_DISPLAY_NAME,
            DocumentsContract.Document.COLUMN_MIME_TYPE,
        };
        try (Cursor cursor = resolver.query(children, projection, null, null, null)) {
            if (cursor == null) throw new IOException("Could not read the selected folder.");
            while (cursor.moveToNext()) {
                String id = cursor.getString(0);
                String name = cursor.getString(1);
                if (name == null || name.contains("/")) throw new IOException("Invalid file name.");
                String path = prefix + name;
                checkPath(path);
                if (DocumentsContract.Document.MIME_TYPE_DIR.equals(cursor.getString(2))) {
                    copyFolder(resolver, tree, id, path + "/", depth + 1);
                } else {
                    try (InputStream input = open(resolver, DocumentsContract.buildDocumentUriUsingTree(tree, id))) {
                        copy(path, input);
                    }
                }
            }
        }
    }

    private static InputStream open(ContentResolver resolver, Uri source) throws IOException {
        InputStream stream = resolver.openInputStream(source);
        if (stream == null) throw new IOException("Could not open the selected game files.");
        return stream;
    }

    private void copy(String path, InputStream source) throws IOException {
        checkPath(path);
        if (files.size() >= MAX_FILES || files.containsKey(path)) {
            throw new IOException("Too many files or a duplicate path in the import.");
        }
        File target = new File(staging, path);
        File parent = target.getParentFile();
        if (!parent.isDirectory() && !parent.mkdirs()) throw new IOException("Could not create " + path);
        if (!target.createNewFile()) throw new IOException("Conflicting path: " + path);
        MessageDigest sha;
        try {
            sha = MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException impossible) {
            throw new AssertionError(impossible);
        }
        long size = 0;
        long nextReport = bytes;
        try (FileOutputStream output = new FileOutputStream(target)) {
            byte[] buffer = new byte[128 * 1024];
            for (int count; (count = source.read(buffer)) != -1;) {
                bytes += count;
                size += count;
                if (bytes > MAX_BYTES) throw new IOException("The import exceeds the 20 GiB limit.");
                if (size > MAX_METADATA && (path.equals(CHECKSUMS) || path.endsWith("/" + CHECKSUMS)
                        || path.equals(RESOURCE_INDEX) || path.endsWith("/" + RESOURCE_INDEX))) {
                    throw new IOException("Import metadata is too large.");
                }
                if (bytes >= nextReport && staging.getUsableSpace() < 16L * 1024 * 1024) {
                    throw new IOException("Not enough free space to finish importing the game files.");
                }
                output.write(buffer, 0, count);
                sha.update(buffer, 0, count);
                if (bytes >= nextReport) {
                    progress.update(files.size(), bytes);
                    nextReport = bytes + 8L * 1024 * 1024;
                }
            }
        }
        files.put(path, new Entry(size, hex(sha.digest())));
    }

    private File verify() throws IOException {
        String prefix = locateClient();
        clientRoot = prefix.isEmpty() ? staging : new File(staging, prefix);
        if (!prefix.isEmpty()) {
            Map<String, Entry> relative = new HashMap<>();
            for (Map.Entry<String, Entry> entry : files.entrySet()) {
                if (entry.getKey().startsWith(prefix)) {
                    relative.put(entry.getKey().substring(prefix.length()), entry.getValue());
                }
            }
            files.clear();
            files.putAll(relative);
        }
        require("index.html");
        require(ARCHIVE_INDEX);
        require(RESOURCE_INDEX);
        require(CHECKSUMS);
        if (files.keySet().stream().noneMatch(path -> path.startsWith("assets/") && path.endsWith(".js"))) {
            throw new IOException("Missing built JavaScript modules under assets/.");
        }
        Map<String, Entry> remaining = new HashMap<>(files);
        remaining.remove(CHECKSUMS);
        try (BufferedReader lines = reader(CHECKSUMS)) {
            for (String line; (line = lines.readLine()) != null;) {
                if (line.length() < 67 || !line.substring(64, 66).equals("  ")) {
                    throw new IOException("Invalid SHA-256 manifest.");
                }
                String path = line.substring(66);
                Entry entry = remaining.remove(path);
                if (entry == null || !entry.digest().equals(line.substring(0, 64))) {
                    throw new IOException("Missing file, duplicate or SHA-256 mismatch: " + path);
                }
            }
        }
        if (!remaining.isEmpty()) throw new IOException("Unlisted file: " + remaining.keySet().iterator().next());

        try (BufferedReader reader = reader(RESOURCE_INDEX)) {
            StringBuilder json = new StringBuilder();
            for (String line; (line = reader.readLine()) != null;) json.append(line).append('\n');
            JSONObject index = new JSONObject(json.toString());
            JSONArray packs = index.getJSONArray("files");
            if (!index.getString("version").equals("p3553") || packs.length() == 0) {
                throw new IOException("Unsupported or empty KartSim resource index.");
            }
            for (int i = 0; i < packs.length(); i++) {
                JSONObject pack = packs.getJSONObject(i);
                String path = "p3553/" + pack.getString("name");
                Entry entry = require(path);
                if (entry.size() != pack.getLong("size") || !entry.digest().equals(pack.getString("sha256"))) {
                    throw new IOException("Resource size or SHA-256 mismatch: " + path);
                }
            }
        } catch (JSONException error) {
            throw new IOException("Invalid KartSim resource index.", error);
        }
        return clientRoot;
    }

    private String locateClient() throws IOException {
        String chosen = null;
        for (String path : files.keySet()) {
            if (!path.equals(CHECKSUMS) && !path.endsWith("/" + CHECKSUMS)) continue;
            String directory = path.substring(0, path.length() - CHECKSUMS.length());
            if (!files.containsKey(directory + "index.html") || !files.containsKey(directory + RESOURCE_INDEX)) continue;
            if (chosen != null) throw new IOException("Multiple prepared game clients found. Choose one client.");
            chosen = directory;
        }
        if (chosen == null) throw new IOException("Could not find a prepared client with index.html, "
            + RESOURCE_INDEX + " and " + CHECKSUMS + " in the same directory.");
        return chosen;
    }

    private Entry require(String path) throws IOException {
        Entry entry = files.get(path);
        if (entry == null || entry.size() == 0) throw new IOException("Missing or empty file: " + path);
        return entry;
    }

    private BufferedReader reader(String path) throws IOException {
        return new BufferedReader(new InputStreamReader(
            new java.io.FileInputStream(new File(clientRoot, path)), StandardCharsets.UTF_8));
    }

    private static void checkPath(String path) throws IOException {
        if (path.isEmpty() || path.length() > 512 || path.indexOf('\\') >= 0
                || path.chars().anyMatch(Character::isISOControl)) {
            throw new IOException("Invalid archive path.");
        }
        for (String component : path.split("/", -1)) {
            if (component.equals(".") || component.equals("..") || component.isEmpty()) {
                throw new IOException("Invalid archive path.");
            }
        }
    }

    private static String hex(byte[] digest) {
        String digits = "0123456789abcdef";
        StringBuilder result = new StringBuilder(digest.length * 2);
        for (byte value : digest) result.append(digits.charAt((value >> 4) & 15)).append(digits.charAt(value & 15));
        return result.toString();
    }

    private static void remove(File file) throws IOException {
        File[] children = Files.isSymbolicLink(file.toPath()) ? null : file.listFiles();
        if (children != null) {
            for (File child : children) remove(child);
        }
        if ((file.exists() || Files.isSymbolicLink(file.toPath())) && !file.delete()) throw new IOException("Could not clean up the previous import.");
    }
}
