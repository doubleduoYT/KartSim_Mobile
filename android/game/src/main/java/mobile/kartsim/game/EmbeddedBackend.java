package mobile.kartsim.game;

final class EmbeddedBackend {
    private static boolean loaded;

    static synchronized boolean available() {
        if (loaded) return true;
        try {
            System.loadLibrary("kartsim_mobile");
            loaded = true;
        } catch (LinkageError ignored) {
            // This build or ABI does not include the experimental backend.
        }
        return loaded;
    }

    static native boolean open(byte[] path);
    static native byte[] dispatch(byte[] request);
    static native void close();
}
