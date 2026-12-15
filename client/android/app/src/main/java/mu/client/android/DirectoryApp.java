package mu.client.android;

import java.util.ArrayList;
import java.util.List;
import org.json.JSONArray;
import org.json.JSONObject;

final class DirectoryApp {
    final String slug, name;

    private DirectoryApp(String slug, String name) {
        this.slug = slug;
        this.name = name;
    }

    static List<DirectoryApp> freeApps(JSONArray items) {
        List<DirectoryApp> result = new ArrayList<>();
        for (int i = 0; i < items.length(); i++) {
            JSONObject item = items.optJSONObject(i);
            if (item == null || !item.optBoolean("public") || item.optInt("price", -1) != 0) continue;
            String slug = item.optString("slug");
            String name = item.optString("name").trim();
            if (!name.isEmpty() && slug.matches("[a-z0-9][a-z0-9-]{1,48}[a-z0-9]"))
                result.add(new DirectoryApp(slug, name));
        }
        return result;
    }
}
